package library

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
)

// ErrNoAudio refuses to assign a new Book or queue a move to a Storage whose "takes audio" flag is off.
var ErrNoAudio = fmt.Errorf("%w: this storage does not take audio", ErrConflict)

// ErrStorageInUse reports that a Storage cannot be replaced or removed while it is referenced or active.
var ErrStorageInUse = errors.New("storage is in use")

// StorageInUseError lists why a Storage cannot be replaced or removed right now.
type StorageInUseError struct {
	Storage string
	Reasons []string
}

func (e *StorageInUseError) Error() string {
	return fmt.Sprintf("storage %q is in use: %s", e.Storage, strings.Join(e.Reasons, "; "))
}

func (e *StorageInUseError) Unwrap() error { return ErrStorageInUse }

// MainStorageName returns the reserved internal name of the Main Storage.
func MainStorageName() string { return mainStorage }

// LibraryID returns the id of this Library, or empty when no further Storage has been attached yet.
func (s *S3Store) LibraryID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.libraryID
}

// HasBooks reports whether the Library holds any published Books or unread manifests.
func (s *S3Store) HasBooks() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.index) > 0 || s.skipped > 0
}

// EnsureLibraryID guarantees that the Main Storage carries library.json and returns its id.
func (s *S3Store) EnsureLibraryID() (string, error) {
	s.mu.Lock()
	id := s.libraryID
	s.mu.Unlock()
	if id != "" {
		return id, nil
	}
	s.op.Lock()
	defer s.op.Unlock()
	s.mu.Lock()
	id = s.libraryID
	s.mu.Unlock()
	if id != "" {
		return id, nil
	}
	if err := s.loadLibraryID(); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.libraryID, nil
}

// mainBucket returns the current Main Storage bucket.
func (s *S3Store) mainBucket() *bucket {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.main
}

// furtherBuckets returns a snapshot of the configured further Storage buckets.
func (s *S3Store) furtherBuckets() []*bucket {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.further)
}

// allBuckets returns a snapshot with the Main Storage first, then all further Storages.
func (s *S3Store) allBuckets() []*bucket {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*bucket, 0, 1+len(s.further))
	out = append(out, s.main)
	out = append(out, s.further...)
	return out
}

// isCurrentBucket reports whether b is still the active bucket for its name.
func (s *S3Store) isCurrentBucket(b *bucket) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b.name == mainStorage {
		return s.main == b
	}
	return s.audio[b.name] == b
}

// AddStorage attaches a new further Storage to the running Library.
// Adding the first further Storage ensures the Main Storage carries library.json.
func (s *S3Store) AddStorage(name, label string, drv storage.Driver, limit int64, takesAudio bool) error {
	if name == "" || name == mainStorage {
		return fmt.Errorf("%w: invalid storage name", ErrInvalid)
	}
	if label == "" {
		label = name
	}
	if _, err := s.EnsureLibraryID(); err != nil {
		return err
	}
	s.op.Lock()
	defer s.op.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.audio[name]; exists {
		return fmt.Errorf("%w: storage %q already exists", ErrConflict, name)
	}
	b := newBucket(drv, name, label, limit, takesAudio, audioTimeout, audioDeleteTimeout, 0, func() time.Time { return s.now() })
	s.audio[name] = b
	s.further = append(s.further, b)
	return nil
}

// UpdateStorageMeta updates label, limit, and takesAudio without touching the driver or active operations.
func (s *S3Store) UpdateStorageMeta(name, label string, limit int64, takesAudio bool) error {
	b, err := s.bucketNamed(name)
	if err != nil {
		return err
	}
	if label == "" {
		label = b.name
	}
	b.setMeta(label, limit, takesAudio)
	return nil
}

// ReplaceStorage swaps the driver and metadata of an existing Storage while Hosting runs.
// It refuses when a plan, hold, move, or active delete uses that Storage.
func (s *S3Store) ReplaceStorage(name, label string, drv storage.Driver, limit int64, takesAudio bool) error {
	_, err := s.ReplaceStorageUndo(name, label, drv, limit, takesAudio)
	return err
}

// ReplaceStorageUndo swaps the driver and metadata like ReplaceStorage and returns a rollback
// function that restores the previous bucket if persisting the change fails.
func (s *S3Store) ReplaceStorageUndo(name, label string, drv storage.Driver, limit int64, takesAudio bool) (func(), error) {
	s.op.Lock()
	defer s.op.Unlock()
	b, ok := s.lookupLocked(name)
	if !ok {
		return nil, &StorageError{Storage: name, reason: "is not configured", kind: ErrStorageUnconfigured}
	}
	if reasons := s.activeUsesLocked(b); len(reasons) > 0 {
		return nil, &StorageInUseError{Storage: b.getLabel(), Reasons: reasons}
	}
	if label == "" {
		label = b.name
	}
	next := newBucket(drv, b.name, label, limit, takesAudio, b.timeout, b.deleteTimeout, b.warn, func() time.Time { return s.now() })
	maps.Copy(next.del.doubt, b.del.doubt)
	s.mu.Lock()
	if b.name == mainStorage {
		s.main = next
	} else {
		s.audio[b.name] = next
		for i, cur := range s.further {
			if cur == b {
				s.further[i] = next
				break
			}
		}
	}
	addedCloser := false
	if c, ok := b.drv.(io.Closer); ok {
		s.oldDrivers = append(s.oldDrivers, c)
		addedCloser = true
	}
	s.mu.Unlock()

	undo := func() {
		s.op.Lock()
		defer s.op.Unlock()
		s.mu.Lock()
		if b.name == mainStorage {
			if s.main == next {
				s.main = b
			}
		} else if s.audio[b.name] == next {
			s.audio[b.name] = b
			for i, cur := range s.further {
				if cur == next {
					s.further[i] = b
					break
				}
			}
		}
		if addedCloser {
			s.oldDrivers = slices.DeleteFunc(s.oldDrivers, func(c io.Closer) bool {
				bc, ok := b.drv.(io.Closer)
				return ok && c == bc
			})
		}
		s.mu.Unlock()
	}
	return undo, nil
}

// RemoveStorage removes a further Storage from the running Library when no record, pending removal,
// plan, hold, move, or active delete uses it. It deletes no files in the Storage.
// To remove the Main Storage when empty, check CanRemoveStorage and close the Library via the manager.
func (s *S3Store) RemoveStorage(name string) error {
	s.op.Lock()
	defer s.op.Unlock()
	b, ok := s.lookupLocked(name)
	if !ok {
		return &StorageError{Storage: name, reason: "is not configured", kind: ErrStorageUnconfigured}
	}
	if reasons := s.removalReasonsLocked(b); len(reasons) > 0 {
		return &StorageInUseError{Storage: b.getLabel(), Reasons: reasons}
	}
	if b.name == mainStorage {
		return &StorageInUseError{Storage: b.getLabel(), Reasons: []string{"the Main Storage must be closed through the storage manager"}}
	}
	s.mu.Lock()
	delete(s.audio, b.name)
	s.further = slices.DeleteFunc(s.further, func(cur *bucket) bool { return cur == b })
	if c, ok := b.drv.(io.Closer); ok {
		s.oldDrivers = append(s.oldDrivers, c)
	}
	s.mu.Unlock()
	return nil
}

// StorageUsage reports why name cannot be removed even when no driver is currently attached for it
// (for example, a further Storage that is locked or unreachable).
func (s *S3Store) StorageUsage(name string) []string {
	s.op.Lock()
	defer s.op.Unlock()
	var reasons []string
	s.mu.Lock()
	if s.skipped > 0 {
		reasons = append(reasons, fmt.Sprintf("%d book manifest(s) could not be read at startup", s.skipped))
	}
	audioCount := 0
	retiredCount := 0
	for _, info := range s.index {
		if storageName(info.AudioStorage) == name {
			audioCount++
		}
		for _, r := range info.Retired {
			if r.Storage == name {
				retiredCount++
				break
			}
		}
	}
	if s.moves != nil {
		for id, to := range s.moves.Moving() {
			dest := to
			if storageName(dest) == "" {
				dest = mainStorage
			}
			src := mainStorage
			if info, ok := s.index[id]; ok {
				if n := storageName(info.AudioStorage); n != "" {
					src = n
				}
			}
			if dest == name || src == name {
				reasons = append(reasons, "a move uses this storage")
				break
			}
		}
	}
	s.mu.Unlock()
	if audioCount > 0 {
		reasons = append(reasons, fmt.Sprintf("%d book(s) keep their audio here", audioCount))
	}
	if retiredCount > 0 {
		reasons = append(reasons, fmt.Sprintf("%d book(s) have retired audio here", retiredCount))
	}
	dummy := &bucket{name: name}
	if len(s.removedIn(dummy)) > 0 {
		reasons = append(reasons, "files are still waiting to be freed")
	}
	return reasons
}

// CanRemoveStorage checks whether name may be removed right now and returns a *StorageInUseError if not.
// Unlike RemoveStorage, it also permits checking the Main Storage when empty and with no further Storages.
func (s *S3Store) CanRemoveStorage(name string) error {
	s.op.Lock()
	defer s.op.Unlock()
	b, ok := s.lookupLocked(name)
	if !ok {
		return &StorageError{Storage: name, reason: "is not configured", kind: ErrStorageUnconfigured}
	}
	if reasons := s.removalReasonsLocked(b); len(reasons) > 0 {
		return &StorageInUseError{Storage: b.getLabel(), Reasons: reasons}
	}
	return nil
}

// removalReasonsLocked lists every reason b cannot be removed. Caller holds op.
func (s *S3Store) removalReasonsLocked(b *bucket) []string {
	var reasons []string
	s.mu.Lock()
	if b.name == mainStorage {
		if len(s.index) > 0 {
			reasons = append(reasons, fmt.Sprintf("%d book(s) are stored in the Main Storage", len(s.index)))
		}
		if s.skipped > 0 {
			reasons = append(reasons, fmt.Sprintf("%d book manifest(s) could not be read at startup", s.skipped))
		}
		if len(s.further) > 0 {
			reasons = append(reasons, fmt.Sprintf("%d other storage(s) are still configured", len(s.further)))
		}
	} else {
		if s.skipped > 0 {
			reasons = append(reasons, fmt.Sprintf("%d book manifest(s) could not be read at startup", s.skipped))
		}
		audioCount := 0
		retiredCount := 0
		for _, info := range s.index {
			if storageName(info.AudioStorage) == b.name {
				audioCount++
			}
			for _, r := range info.Retired {
				if r.Storage == b.name {
					retiredCount++
					break
				}
			}
		}
		if audioCount > 0 {
			reasons = append(reasons, fmt.Sprintf("%d book(s) keep their audio here", audioCount))
		}
		if retiredCount > 0 {
			reasons = append(reasons, fmt.Sprintf("%d book(s) have retired audio here", retiredCount))
		}
	}
	s.mu.Unlock()
	if len(s.removedIn(b)) > 0 {
		reasons = append(reasons, "files are still waiting to be freed")
	}
	return append(reasons, s.activeUsesLocked(b)...)
}

// lookupLocked returns the current bucket for name. Caller holds op.
func (s *S3Store) lookupLocked(name string) (*bucket, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if storageName(name) == "" {
		return s.main, s.main != nil
	}
	b, ok := s.audio[name]
	return b, ok
}

// activeUsesLocked reports active plans, holds, moves, or deletes touching b. Caller holds op.
func (s *S3Store) activeUsesLocked(b *bucket) []string {
	var reasons []string
	now := s.now()
	for id, p := range s.plans {
		if !now.Before(p.expires) {
			delete(s.plans, id)
			continue
		}
		if len(p.blobs[b]) > 0 || len(p.sending[b]) > 0 {
			reasons = append(reasons, "a publish is in progress")
			break
		}
	}
	for p := range s.holds {
		if len(p.blobs[b]) > 0 || len(p.sending[b]) > 0 {
			reasons = append(reasons, "a publish or move holds this storage")
			break
		}
	}
	if s.moves != nil {
		s.mu.Lock()
		for id, to := range s.moves.Moving() {
			dest := to
			if storageName(dest) == "" {
				dest = mainStorage
			}
			src := mainStorage
			if info, ok := s.index[id]; ok {
				if name := storageName(info.AudioStorage); name != "" {
					src = name
				}
			}
			if dest == b.name || src == b.name {
				reasons = append(reasons, "a move uses this storage")
				break
			}
		}
		s.mu.Unlock()
	}
	if b.del.sha != "" {
		reasons = append(reasons, "a cleanup delete is running")
	}
	return reasons
}

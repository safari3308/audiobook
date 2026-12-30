package library

// The further Storages of a Library (ADR-0014): the audio of a Book may live in one of them, its Audio
// Storage, while the Main Storage keeps everything else.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
)

const (
	// mainStorage names the Main Storage. A record never carries it: it has no audioStorage instead.
	mainStorage = "main"
	// libraryKey says which Library a bucket belongs to, and which of its Storages it is.
	libraryKey = "library.json"
	// audioTimeout bounds one call to an Audio Storage, which may be a server at home that is switched off. In a
	// listing it bounds the wait for each page.
	audioTimeout = 20 * time.Second
)

// ErrStorageUnavailable says that a Storage cannot be used now. The error that wraps it is a *StorageError.
var ErrStorageUnavailable = errors.New("storage unavailable")

// ErrStillDeleting is the ErrStorageUnavailable that ends by itself after a while (see stillDeleting).
var ErrStillDeleting = fmt.Errorf("%w: still deleting", ErrStorageUnavailable)

// ErrStorageRefused is the ErrStorageUnavailable that waiting does not end: a Storage that is not configured, or
// whose bucket is not the one the records mean.
var ErrStorageRefused = fmt.Errorf("%w: refused", ErrStorageUnavailable)

// The two ways a Storage is refused: its bucket is not the one the records mean, or there is none.
var (
	ErrStorageForeign      = fmt.Errorf("%w: another bucket", ErrStorageRefused)
	ErrStorageUnconfigured = fmt.Errorf("%w: not configured", ErrStorageRefused)
)

func refused(name, reason string) error {
	return &StorageError{Storage: name, reason: reason, kind: ErrStorageForeign}
}

// StorageError names the Storage a request could not use. Its message is fit to be shown to people.
type StorageError struct {
	Storage string
	reason  string
	kind    error
}

func (e *StorageError) Error() string { return fmt.Sprintf("storage %q %s", e.Storage, e.reason) }

func (e *StorageError) Unwrap() error { return e.kind }

func storageError(name, reason string) error {
	return &StorageError{Storage: name, reason: reason, kind: ErrStorageUnavailable}
}

// unreachable logs why a call to b failed and returns an error that does not repeat it.
func unreachable(b *bucket, err error) error {
	log.Printf("storage: %s: %v", b.name, err)
	return storageError(b.getLabel(), "is unavailable")
}

// S3Option adds to a Library in object storage.
type S3Option func(*S3Store)

// WithAudioStorage adds a further Storage that Books may keep their audio in, with the bytes it may hold; 0 is
// no limit. No request is made to it until a Book needs it, so that Hosting starts while it is off.
func WithAudioStorage(name string, drv storage.Driver, limit int64) S3Option {
	return func(s *S3Store) {
		b := newBucket(drv, name, name, limit, true, audioTimeout, audioDeleteTimeout, 0, func() time.Time { return s.now() })
		s.audio[name] = b
		s.further = append(s.further, b)
	}
}

type libraryFile struct {
	ID string `json:"id"`
	// Storage is the name the bucket was taken under. Records find their audio by it, so a bucket that is
	// configured under another name, or a second time under another address, is not used.
	Storage string `json:"storage"`
}

// readLibraryID reads the libraryFile of b. The error is ErrObjectNotFound when b has none, and errBadLibraryID
// when what it has is not one.
func readLibraryID(ctx context.Context, b *bucket) (libraryFile, error) {
	ctx, cancel := context.WithTimeout(ctx, b.timeout)
	defer cancel()
	rc, _, err := b.drv.Open(ctx, libraryKey, nil)
	b.count(1)
	if err != nil {
		return libraryFile{}, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, 1<<10))
	if err != nil {
		return libraryFile{}, err
	}
	var f libraryFile
	if json.Unmarshal(data, &f) != nil || f.ID == "" || f.Storage == "" {
		return libraryFile{}, errBadLibraryID
	}
	return f, nil
}

var errBadLibraryID = errors.New(libraryKey + " does not hold a Library id and a Storage name")

func writeLibraryIDContext(parent context.Context, b *bucket, id string) error {
	data, err := json.Marshal(libraryFile{ID: id, Storage: b.name})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(parent, b.timeout)
	defer cancel()
	err = b.drv.Put(ctx, libraryKey, data, "application/json")
	b.count(1)
	return err
}

func writeLibraryID(b *bucket, id string) error {
	return writeLibraryIDContext(context.Background(), b, id)
}

// ours refuses an Audio Storage whose libraryFile is of another Library, or of another Storage of this one.
func (s *S3Store) ours(b *bucket, f libraryFile) error {
	switch {
	case f.ID != s.LibraryID():
		return foreign(b)
	case f.Storage == b.name:
		return nil
	case f.Storage == mainStorage:
		return refused(b.name, "is the bucket of the Main Storage under another address: give it a bucket of its own")
	}
	return refused(b.name, fmt.Sprintf("holds the files of storage %q: configure it under the name %q again, and name no bucket twice", f.Storage, f.Storage))
}

func foreign(b *bucket) error {
	return refused(b.name, "belongs to another Library, or holds files without a Library id")
}

// PeekLibraryID reads an existing library.json id from the Main Storage without creating one.
// Calling this explicitly (rather than in NewS3Store) preserves the pinned request trace of
// single-Storage Libraries while letting Hosting's storage manager verify ownership (spec 039).
func (s *S3Store) PeekLibraryID() (string, error) {
	if id := s.LibraryID(); id != "" {
		return id, nil
	}
	main := s.mainBucket()
	f, err := readLibraryID(context.Background(), main)
	if errors.Is(err, ErrObjectNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if f.Storage != mainStorage {
		return "", fmt.Errorf("the bucket of the Main Storage is that of storage %q: give the Main Storage its own bucket", f.Storage)
	}
	s.mu.Lock()
	s.libraryID = f.ID
	s.mu.Unlock()
	return f.ID, nil
}

// loadLibraryIDContext reads the id of this Library from the Main Storage, and makes one when there is none.
func (s *S3Store) loadLibraryIDContext(parent context.Context) error {
	main := s.mainBucket()
	f, err := readLibraryID(parent, main)
	if err == nil && f.Storage != mainStorage {
		return fmt.Errorf("the bucket of the Main Storage is that of storage %q: give the Main Storage its own bucket", f.Storage)
	}
	id := f.ID
	if errors.Is(err, ErrObjectNotFound) {
		// A new id would lock out every Storage that has the lost one.
		if name := s.recordedStorage(); name != "" {
			return fmt.Errorf("%s is missing from the bucket of the Main Storage, and a book has its audio in storage %q: restore it, "+
				`as {"id":"<the id in the %s of that storage>","storage":"%s"}`, libraryKey, name, libraryKey, mainStorage)
		}
		raw := make([]byte, 16)
		if _, err := rand.Read(raw); err != nil {
			return err
		}
		id = hex.EncodeToString(raw)
		err = writeLibraryIDContext(parent, main, id)
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.libraryID = id
	s.mu.Unlock()
	return nil
}

// recordedStorage returns the name of a further Storage that a record names, or "".
func (s *S3Store) recordedStorage() string {
	for _, info := range s.index {
		if name := storageName(info.AudioStorage); name != "" {
			return name
		}
		for _, r := range info.Retired {
			if r.Storage != mainStorage {
				return r.Storage
			}
		}
	}
	return ""
}

// identify refuses an Audio Storage that cannot be read or is not this Library's. unclaimed is true, without an
// error, for one that holds no id yet.
func (s *S3Store) identify(ctx context.Context, b *bucket) (unclaimed bool, err error) {
	f, err := readLibraryID(ctx, b)
	switch {
	case errors.Is(err, ErrObjectNotFound):
		return true, nil
	case errors.Is(err, errBadLibraryID):
		return false, foreign(b)
	case err != nil:
		return false, unreachable(b, err)
	}
	return false, s.ours(b, f)
}

// audioListing lists the blobs of an Audio Storage that belongs to this Library. A Storage that holds no blobs
// and no id becomes ours. One with another id or name, or with blobs and no id, is refused.
func (s *S3Store) audioListing(ctx context.Context, b *bucket) (map[string]ObjectInfo, error) {
	unclaimed, err := s.identify(ctx, b)
	if err != nil {
		return nil, err
	}
	ctx, _, cancel := listContext(ctx, b.timeout, listTotal)
	defer cancel()
	have, err := b.blobs(ctx)
	if err != nil {
		return nil, unreachable(b, err)
	}
	s.settle(b, have)
	if unclaimed {
		if len(have) > 0 {
			return nil, foreign(b)
		}
		if err := writeLibraryID(b, s.LibraryID()); err != nil {
			return nil, unreachable(b, err)
		}
	}
	return have, nil
}

// storageName is the value of a record's audioStorage for name: empty for the Main Storage.
func storageName(name string) string {
	if name == mainStorage {
		return ""
	}
	return name
}

// wantedStorage says where the audio of a publish goes. A published Book keeps its Audio Storage, and a wish
// for another one is a conflict; a new Book goes where wish says, or to the Main Storage.
func (s *S3Store) wantedStorage(existing Info, exists bool, wish string) (string, error) {
	if !exists {
		return storageName(wish), nil
	}
	current := storageName(existing.AudioStorage)
	if wish != "" && storageName(wish) != current {
		shown := current
		if shown == "" {
			shown = s.mainBucket().getLabel()
		}
		return "", fmt.Errorf("%w: the audio of this book is in storage %q", ErrConflict, shown)
	}
	return current, nil
}

// bucketNamed returns the bucket of a record's audioStorage.
func (s *S3Store) bucketNamed(name string) (*bucket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if storageName(name) == "" {
		return s.main, nil
	}
	b, ok := s.audio[name]
	if !ok {
		return nil, &StorageError{Storage: name, reason: "is not configured", kind: ErrStorageUnconfigured}
	}
	return b, nil
}

// hold keeps the cleanup away from the blobs of files until release is called. It is for a commit that looks at
// an Audio Storage without holding op, and may have no plan: Hosting could have restarted since. It returns
// once none of the blobs is being deleted.
func (s *S3Store) hold(files []File, audio *bucket) (release func()) {
	p := &plannedBook{blobs: map[*bucket]map[string]bool{}}
	s.blobsByBucket(p.blobs, files, audio)
	s.op.Lock()
	s.holds[p] = true
	wait := audio.busy(p.blobs[audio])
	s.op.Unlock()
	if wait != nil {
		<-wait
	}
	return func() {
		s.op.Lock()
		defer s.op.Unlock()
		delete(s.holds, p)
	}
}

// openAudio streams a blob of an Audio Storage. The answer has to start within the timeout of the Storage; the
// content may take longer.
func (s *S3Store) openAudio(b *bucket, key string) (io.ReadCloser, error) {
	ctx, cancel := s.ctx()
	late := time.AfterFunc(b.timeout, cancel)
	rc, _, err := b.drv.Open(ctx, key, nil)
	b.count(1)
	if !late.Stop() && err == nil {
		_ = rc.Close()
		err = context.DeadlineExceeded
	}
	if err != nil {
		cancel()
		if errors.Is(err, ErrObjectNotFound) {
			return nil, err
		}
		return nil, unreachable(b, err)
	}
	return &cancelCloser{ReadCloser: rc, cancel: cancel}, nil
}

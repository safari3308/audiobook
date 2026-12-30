package library

// An unpublish frees the space of a Book at once, whatever the age of its files (spec 037, FR-26). Before the
// record goes, the files are listed in `removed/<id>.json` in the Main Storage, so that the cleanup still knows
// them when a Storage is off or Hosting stops. A listed file is deleted only when nothing uses it.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"slices"
	"strings"
	"time"
)

const (
	removedPrefix = "removed/"
	// maxRemovedBytes limits one entry, which holds the files of every unpublish of a Book that is not done.
	maxRemovedBytes = 4 * MaxPackageBytes
	// removedRetry is when a cleanup is asked for again while listed files are left, such as those of a Storage
	// that was off.
	removedRetry = time.Hour
)

// removedRecord is what one unpublish left to delete.
type removedRecord struct {
	// PublishedAt tells the unpublished record from one the Book was published with since.
	PublishedAt  time.Time `json:"publishedAt"`
	AudioStorage string    `json:"audioStorage,omitempty"`
	Files        []File    `json:"files"`
}

// removedEntry is the stored `removed/<id>.json`.
type removedEntry struct {
	Records []removedRecord `json:"records"`
}

// removal is one entry in memory. It is guarded by op.
type removal struct {
	records []removedRecord
	// seq changes with each unpublish of the Book, so that a cleanup does not take the files of one that came
	// after its listing for gone.
	seq uint64
	// dirty says that the stored entry lists more than records does.
	dirty bool
}

func removedKey(id string) string { return removedPrefix + id + ".json" }

// storedName is the name of the Storage of one file of a record with this audioStorage.
func storedName(path, audioStorage string) string {
	if name := storageName(audioStorage); name != "" && audioRe.MatchString(path) {
		return name
	}
	return mainStorage
}

type storedBlob struct{ storage, sha string }

// without returns records less the files that drop answers true for, and the records that are then empty. It
// does not change what records points to.
func without(records []removedRecord, drop func(storage string, f File) bool) (out []removedRecord, changed bool) {
	for _, r := range records {
		var keep []File
		for _, f := range r.Files {
			if drop(storedName(f.Path, r.AudioStorage), f) {
				changed = true
				continue
			}
			keep = append(keep, f)
		}
		if len(keep) > 0 {
			r.Files = keep
			out = append(out, r)
		}
	}
	return out, changed
}

// addRemoved returns the records of the entry of a Book after info was unpublished, with the retired files of its
// moved audio. The caller holds op.
func (s *S3Store) addRemoved(id string, info Info) []removedRecord {
	next := []removedRecord{{PublishedAt: info.Manifest.PublishedAt, AudioStorage: info.AudioStorage, Files: info.Files}}
	for _, r := range info.Retired {
		next = append(next, removedRecord{PublishedAt: info.Manifest.PublishedAt, AudioStorage: storageName(r.Storage), Files: r.Files})
	}
	old := s.removed[id]
	if old == nil {
		return next
	}
	listed := map[storedBlob]bool{}
	for _, r := range next {
		for _, f := range r.Files {
			listed[storedBlob{storedName(f.Path, r.AudioStorage), f.SHA256}] = true
		}
	}
	kept, _ := without(old.records, func(storage string, f File) bool { return listed[storedBlob{storage, f.SHA256}] })
	return append(kept, next...)
}

// saveRemoved writes the entry of a Book, or removes it when records is empty. ctx bounds the request.
func (s *S3Store) saveRemoved(ctx context.Context, id string, records []removedRecord) error {
	main := s.mainBucket()
	if len(records) == 0 {
		err := main.drv.Delete(ctx, removedKey(id))
		main.count(1)
		return err
	}
	data, err := json.Marshal(removedEntry{Records: records})
	if err != nil {
		return err
	}
	err = main.drv.Put(ctx, removedKey(id), data, "application/json")
	main.count(1)
	return err
}

func (s *S3Store) readRemovedContext(parent context.Context, key string) (removedEntry, error) {
	ctx, cancel := context.WithTimeout(parent, callTimeout)
	defer cancel()
	main := s.mainBucket()
	rc, _, err := main.drv.Open(ctx, key, nil)
	main.count(1)
	if err != nil {
		return removedEntry{}, err
	}
	defer rc.Close()
	var e removedEntry
	err = json.NewDecoder(io.LimitReader(rc, maxRemovedBytes)).Decode(&e)
	return e, err
}

// loadRemovedContext reads the entries an earlier process left, deriving timeouts from parent.
func (s *S3Store) loadRemovedContext(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, callTimeout)
	defer cancel()
	main := s.mainBucket()
	objs, err := main.list(ctx, removedPrefix)
	if err != nil {
		return err
	}
	for _, o := range objs {
		if parent.Err() != nil {
			return parent.Err()
		}
		id, ok := strings.CutSuffix(strings.TrimPrefix(o.Key, removedPrefix), ".json")
		if !ok || !ValidID(id) {
			continue
		}
		e, err := s.readRemovedContext(parent, o.Key)
		if parent.Err() != nil {
			return parent.Err()
		}
		if err != nil {
			log.Printf("storage: cannot read the removed files of book %s; they are left to the ordinary cleanup: %v", id, err)
			continue
		}
		records := e.Records
		if info, published := s.index[id]; published {
			records = slices.DeleteFunc(records, func(r removedRecord) bool { return r.PublishedAt.Equal(info.Manifest.PublishedAt) })
			if len(records) != len(e.Records) {
				dropCtx, stop := context.WithTimeout(parent, unpublishTimeout)
				if err := s.saveRemoved(dropCtx, id, records); err != nil {
					log.Printf("storage: book %s: %v", id, err)
				}
				stop()
			}
		}
		if len(records) == 0 {
			continue
		}
		s.removed[id] = &removal{records: records}
		for _, r := range records {
			for _, f := range r.Files {
				s.inherited[storedBlob{storedName(f.Path, r.AudioStorage), f.SHA256}] = true
			}
		}
	}
	if len(s.removed) > 0 {
		s.requestGC()
	}
	return nil
}

// dropRemoved forgets the entries of a Library that is about to be filled by a migration: it is not served, so
// nothing is deleting in it, and what they listed goes with the ordinary cleanup.
func (s *S3Store) dropRemoved(ctx context.Context) error {
	s.op.Lock()
	defer s.op.Unlock()
	for id := range s.removed {
		if err := s.saveRemoved(ctx, id, nil); err != nil {
			return fmt.Errorf("removed files of book %s: %w", id, err)
		}
		delete(s.removed, id)
	}
	clear(s.inherited)
	return nil
}

func (s *S3Store) requestGC() {
	select {
	case s.gcWanted <- struct{}{}:
	default: // already requested
	}
}

// removedIn returns the blobs that entries list in b. The caller holds op.
func (s *S3Store) removedIn(b *bucket) map[string]bool {
	out := map[string]bool{}
	for _, r := range s.removed {
		for _, rec := range r.records {
			for _, f := range rec.Files {
				if storedName(f.Path, rec.AudioStorage) == b.name {
					out[f.SHA256] = true
				}
			}
		}
	}
	return out
}

// recordedBlobs returns the blobs that published Books have in b.
func (s *S3Store) recordedBlobs(b *bucket) map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]bool{}
	for _, info := range s.index {
		for _, f := range info.Files {
			if storedName(f.Path, info.AudioStorage) == b.name {
				out[f.SHA256] = true
			}
		}
	}
	return out
}

// forget takes blobs that are no longer in b off the entries. The caller holds op.
func (s *S3Store) forget(b *bucket, gone map[string]bool) {
	if len(gone) == 0 {
		return
	}
	for _, r := range s.removed {
		records, changed := without(r.records, func(storage string, f File) bool { return storage == b.name && gone[f.SHA256] })
		if changed {
			r.records, r.dirty = records, true
		}
	}
}

// cleaning is what one cleanup of a bucket knows about the entries from before it listed the bucket.
type cleaning struct {
	// first holds the blobs to delete whatever their age.
	first map[string]bool
	seq   map[string]uint64
	// retired holds the Books with retired files that are due, with that time.
	retired map[string]time.Time
}

func (s *S3Store) startRemoval(ctx context.Context, b *bucket) (cleaning, error) {
	if err := s.op.LockIdle(ctx); err != nil {
		return cleaning{}, err
	}
	defer s.op.Unlock()
	c := cleaning{first: s.removedIn(b), seq: map[string]uint64{}}
	for id, r := range s.removed {
		c.seq[id] = r.seq
	}
	c.retired = s.retiredDue(b, c.first)
	return c, nil
}

// dueBlobs returns the blobs a cleanup is to delete if nothing uses them: the listed ones first, then those that are
// older than gcGrace.
func (s *S3Store) dueBlobs(have map[string]ObjectInfo, c cleaning) []string {
	var listed, old []string
	for sha, o := range have {
		switch {
		case c.first[sha]:
			listed = append(listed, sha)
		case s.now().Sub(o.LastModified) >= gcGrace:
			old = append(old, sha)
		}
	}
	return append(listed, old...)
}

// finishRemoval takes off the entries what b no longer holds, going by its listing have, and what a published
// Book uses, which the unpublish of that Book lists again. Then it stores the entries that changed, and removes
// those with nothing left. It lets go of op after each entry, so an unpublish waits for one write at most.
func (s *S3Store) finishRemoval(ctx context.Context, b *bucket, c cleaning, have map[string]ObjectInfo) error {
	if err := s.op.LockIdle(ctx); err != nil {
		return err
	}
	ids := slices.Sorted(maps.Keys(s.removed))
	s.op.Unlock()
	errs := []error{s.finishRetired(ctx, b, c, have)}
	for _, id := range ids {
		if err := s.finishEntry(ctx, id, b, c, have); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			errs = append(errs, fmt.Errorf("removed files of book %s: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

// finishEntry is finishRemoval for the entry of one Book.
func (s *S3Store) finishEntry(ctx context.Context, id string, b *bucket, c cleaning, have map[string]ObjectInfo) error {
	if err := s.op.LockIdle(ctx); err != nil {
		return err
	}
	defer s.op.Unlock()
	if !s.isCurrentBucket(b) {
		return nil
	}
	r := s.removed[id]
	if r == nil {
		return nil
	}
	recorded := s.recordedBlobs(b)
	seq, listed := c.seq[id]
	listed = listed && seq == r.seq // else the listing may be older than the files
	records, changed := without(r.records, func(storage string, f File) bool {
		if storage != b.name {
			return false
		}
		_, there := have[f.SHA256]
		return recorded[f.SHA256] || listed && !there
	})
	if changed {
		r.records, r.dirty = records, true
	}
	if !r.dirty {
		return nil
	}
	saveCtx, cancel := context.WithTimeout(ctx, gcCallTimeout)
	defer cancel()
	if err := s.saveRemoved(saveCtx, id, r.records); err != nil {
		return err
	}
	r.dirty = false
	if len(r.records) == 0 {
		delete(s.removed, id)
	}
	return nil
}

// retryRemoved asks for another cleanup later while a Storage that is configured has listed files, or retired
// files that are due, left.
func (s *S3Store) retryRemoved(ctx context.Context) {
	if s.op.LockIdle(ctx) != nil {
		return
	}
	defer s.op.Unlock()
	main := s.mainBucket()
	left := len(s.removedIn(main)) > 0
	for _, b := range s.furtherBuckets() {
		left = left || len(s.removedIn(b)) > 0
	}
	s.mu.Lock()
	s.retiredBlobs(func(_ string, _ *bucket, r Retired) { left = left || s.due(r) })
	s.mu.Unlock()
	if !left || s.retrying {
		return
	}
	s.retrying = true
	time.AfterFunc(s.retryAfter, func() {
		s.op.Lock()
		s.retrying = false
		s.op.Unlock()
		s.requestGC()
	})
}

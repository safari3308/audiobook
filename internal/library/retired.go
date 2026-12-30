package library

// A Book whose audio was moved keeps the old files for retireAfter (spec 037, FR-16): a Listener may still hold a
// link to one. The record lists them in `retired`, so that they survive a restart. Until then they are in use;
// after it they are deleted like the files of an unpublished Book, whatever their age, unless something uses them.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// retireAfter is how long the old files of a moved Book stay.
const retireAfter = 24 * time.Hour

// Retired is the audio a move left behind in one Storage.
type Retired struct {
	// Storage is the name of the Storage the files are in; "main" is the Main Storage.
	Storage string    `json:"storage"`
	Until   time.Time `json:"until"`
	Files   []File    `json:"files"`
}

// keepRetired returns retired less the files that a record with files and audioStorage uses where they are, and
// without the entries that are then empty. It does not change what retired points to.
func keepRetired(retired []Retired, files []File, audioStorage string) []Retired {
	used := map[storedBlob]bool{}
	for _, f := range files {
		used[storedBlob{storedName(f.Path, audioStorage), f.SHA256}] = true
	}
	var out []Retired
	for _, r := range retired {
		r.Files = slices.DeleteFunc(slices.Clone(r.Files), func(f File) bool { return used[storedBlob{r.Storage, f.SHA256}] })
		if len(r.Files) > 0 {
			out = append(out, r)
		}
	}
	return out
}

// addRetired adds next to retired, in one entry per Storage that stays until the later time.
func addRetired(retired []Retired, next Retired) []Retired {
	out := slices.Clone(retired)
	i := slices.IndexFunc(out, func(r Retired) bool { return r.Storage == next.Storage })
	if i < 0 {
		return append(out, next)
	}
	have := map[string]bool{}
	for _, f := range next.Files {
		have[f.SHA256] = true
	}
	for _, f := range out[i].Files {
		if !have[f.SHA256] {
			next.Files = append(next.Files, f)
		}
	}
	if out[i].Until.After(next.Until) {
		next.Until = out[i].Until
	}
	out[i] = next
	return out
}

func recordOf(info Info) record {
	return record{Manifest: info.Manifest, Files: info.Files, AudioStorage: info.AudioStorage, Retired: info.Retired}
}

var errRecordTooLarge = fmt.Errorf("%w: the manifest and file list are larger than %d MB", ErrInvalid, MaxPackageBytes>>20)

// encodeRecord refuses a record that readRecord could not read back after a restart.
func encodeRecord(rec record) ([]byte, error) {
	data, err := json.Marshal(rec)
	if err == nil && len(data) > MaxPackageBytes {
		err = errRecordTooLarge
	}
	return data, err
}

// putRecord writes the record of a Book in the Main Storage. The caller holds op.
func (s *S3Store) putRecord(ctx context.Context, id string, data []byte) error {
	main := s.mainBucket()
	err := main.drv.Put(ctx, bookPrefix+id+"/"+manifestName, data, "application/json")
	main.count(1)
	return err
}

// retiredBlobs calls fn for each retired blob in the bucket of a configured Storage. The caller holds mu.
func (s *S3Store) retiredBlobs(fn func(id string, b *bucket, r Retired)) {
	for id, info := range s.index {
		for _, r := range info.Retired {
			b := s.main
			if r.Storage != mainStorage {
				b = s.audio[r.Storage]
			}
			if b != nil {
				fn(id, b, r)
			}
		}
	}
}

// due says whether a retired entry is to be deleted now.
func (s *S3Store) due(r Retired) bool { return !s.now().Before(r.Until) }

// retiredDue adds to first the blobs of b whose time has come, and returns the Books that list them with that
// time.
func (s *S3Store) retiredDue(b *bucket, first map[string]bool) map[string]time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	books := map[string]time.Time{}
	s.retiredBlobs(func(id string, at *bucket, r Retired) {
		if at != b || !s.due(r) {
			return
		}
		books[id] = r.Until
		for _, f := range r.Files {
			first[f.SHA256] = true
		}
	})
	return books
}

// finishRetired takes off the records what b no longer holds, going by its listing have, and what a record uses
// there, which the ordinary rules then look after. Only the entries that were due before the listing are looked
// at: the listing is older than the files of a later move.
func (s *S3Store) finishRetired(ctx context.Context, b *bucket, c cleaning, have map[string]ObjectInfo) error {
	var errs []error
	for id, until := range c.retired {
		if err := s.finishRetiredBook(ctx, id, until, b, have); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			errs = append(errs, fmt.Errorf("retired files of book %s: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

func (s *S3Store) finishRetiredBook(ctx context.Context, id string, until time.Time, b *bucket, have map[string]ObjectInfo) error {
	if err := s.op.LockIdle(ctx); err != nil {
		return err
	}
	defer s.op.Unlock()
	if !s.isCurrentBucket(b) {
		return nil
	}
	recorded := s.recordedBlobs(b)
	s.mu.Lock()
	info, ok := s.index[id]
	s.mu.Unlock()
	if !ok {
		return nil // unpublished: the files are listed in removed/
	}
	var next []Retired
	changed := false
	for _, r := range info.Retired {
		if r.Storage == b.name && r.Until.Equal(until) {
			n := len(r.Files)
			r.Files = slices.DeleteFunc(slices.Clone(r.Files), func(f File) bool {
				_, there := have[f.SHA256]
				return !there || recorded[f.SHA256]
			})
			changed = changed || len(r.Files) != n
		}
		if len(r.Files) > 0 {
			next = append(next, r)
		}
	}
	if !changed {
		return nil
	}
	info.Retired = next
	data, err := encodeRecord(recordOf(info))
	if err != nil {
		return err
	}
	saveCtx, cancel := context.WithTimeout(ctx, gcCallTimeout)
	defer cancel()
	if err := s.putRecord(saveCtx, id, data); err != nil {
		return err
	}
	s.mu.Lock()
	s.index[id] = info
	s.mu.Unlock()
	return nil
}

// scheduleRetired asks for a cleanup when the next retired files are due.
func (s *S3Store) scheduleRetired() {
	s.op.Lock()
	defer s.op.Unlock()
	var next time.Time
	s.mu.Lock()
	s.retiredBlobs(func(_ string, _ *bucket, r Retired) {
		if !s.due(r) && (next.IsZero() || r.Until.Before(next)) {
			next = r.Until
		}
	})
	s.mu.Unlock()
	if s.retireTimer != nil {
		s.retireTimer.Stop()
		s.retireTimer = nil
	}
	if !next.IsZero() {
		s.retireTimer = time.AfterFunc(next.Sub(s.now()), func() {
			s.requestGC()
			s.scheduleRetired()
		})
	}
}

// startRetired is scheduleRetired after a start. The process before may have been deleting what is due.
func (s *S3Store) startRetired() {
	s.mu.Lock()
	s.retiredBlobs(func(_ string, b *bucket, r Retired) {
		if !s.due(r) {
			return
		}
		for _, f := range r.Files {
			s.inherited[storedBlob{b.name, f.SHA256}] = true
		}
		s.requestGC()
	})
	s.mu.Unlock()
	s.scheduleRetired()
}

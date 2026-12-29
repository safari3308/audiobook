package library

// The cleanup of Audio Storages (spec 037, FR-20). One may be a single disk at home that needs seconds, or a
// minute, for one delete, so it is not cleaned as the Main Storage is: one blob at a time, without op held, and
// beside the cleanup of the other Storages.

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// audioDeleteTimeout bounds one delete in an Audio Storage.
	audioDeleteTimeout = 60 * time.Second
	// doubtTTL is how long after a delete that failed a blob that is still listed stays suspect: the Storage may
	// have gone on with the delete.
	doubtTTL = 10 * time.Minute
)

// cleanupGate lets one cleanup of a bucket run. A request made while it runs is answered by another one after it,
// by the same caller.
type cleanupGate struct {
	mu    sync.Mutex
	again atomic.Bool
}

// run calls clean unless a cleanup is already running, which will then run once more.
func (g *cleanupGate) run(ctx context.Context, clean func() error) error {
	var err error
	g.again.Store(true)
	for ctx.Err() == nil && g.again.Load() && g.mu.TryLock() {
		g.again.Store(false)
		err = clean()
		g.mu.Unlock()
	}
	if err == nil {
		err = ctx.Err()
	}
	return err
}

// deletion is the blob of an Audio Storage that is being deleted, and those a delete may still remove. It is
// guarded by op.
type deletion struct {
	sha  string
	done chan struct{} // closed when the delete of sha ends
	// doubt holds the blobs of deletes that failed.
	doubt map[string]doubted
}

// doubted is a blob whose delete failed at at. was is when the Storage said the blob was written, before the
// delete: anything newer was sent again. It is by the clock of the Storage, which may differ from ours.
type doubted struct {
	at, was time.Time
}

// GC deletes blobs no manifest references that are older than gcGrace, in every Storage. It stops when ctx ends;
// stopping at any point is safe, because the next run lists the blobs again and finds what is left. The
// Storages are cleaned beside each other, and a call made while one is still busy does not wait for it.
func (s *S3Store) GC(ctx context.Context) error {
	if len(s.audio) == 0 {
		return s.main.gate.run(ctx, func() error { return s.cleanMain(ctx) })
	}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	clean := func(b *bucket, fn func() error) {
		wg.Go(func() {
			if err := b.gate.run(ctx, fn); err != nil {
				mu.Lock()
				defer mu.Unlock()
				errs = append(errs, fmt.Errorf("storage %q: %w", b.label, err))
			}
		})
	}
	clean(s.main, func() error { return s.cleanMain(ctx) })
	for _, b := range s.audio {
		clean(b, func() error { return s.cleanAudio(ctx, b) })
	}
	wg.Wait()
	return errors.Join(errs...)
}

// cleanAudio cleans one Audio Storage, if it carries the id of this Library and its own name. It takes none.
func (s *S3Store) cleanAudio(ctx context.Context, b *bucket) error {
	if s.skipped > 0 { // a record that could not be read may name any Storage
		return nil
	}
	f, err := readLibraryID(ctx, b)
	switch {
	case errors.Is(err, ErrObjectNotFound): // never used, or not ours
		return nil
	case err != nil:
		return err
	}
	if err := s.ours(b, f); err != nil {
		return err
	}
	// A record that names a Storage we do not have may mean any bucket, under another name.
	if name := s.unconfigured(); name != "" {
		return fmt.Errorf("nothing is deleted while a Book has its audio in storage %q, which is not configured", name)
	}
	listCtx, cancel := context.WithTimeout(ctx, b.timeout)
	have, err := b.blobs(listCtx)
	cancel()
	if err != nil {
		return err
	}
	s.settle(b, have)
	var old []string
	for sha, o := range have {
		if s.now().Sub(o.LastModified) >= gcGrace {
			old = append(old, sha)
		}
	}
	var firstErr error
	failed := 0 // deletes in a row
	for i, sha := range old {
		if err := ctx.Err(); err != nil {
			return err
		}
		tried, err := s.removeAudio(ctx, b, sha, have[sha].LastModified)
		switch {
		case err != nil:
			if firstErr == nil {
				firstErr = err
			}
			if failed++; failed == gcMaxFailures {
				return fmt.Errorf("%d blobs left for the next run: %w", len(old)-i-1, firstErr)
			}
		case tried:
			failed = 0
		}
	}
	return firstErr
}

// removeAudio deletes one blob of an Audio Storage unless something uses it, and says whether it tried. The blob
// is marked under op and deleted without it, so that no commit waits for the Storage; a plan that needs the
// blob waits for the delete (see busy). was is when the blob was written.
func (s *S3Store) removeAudio(ctx context.Context, b *bucket, sha string, was time.Time) (bool, error) {
	if err := s.op.LockIdle(ctx); err != nil {
		return false, err
	}
	if s.blobsInUse()[b][sha] {
		s.op.Unlock()
		return false, nil
	}
	done := make(chan struct{})
	b.del.sha, b.del.done = sha, done
	s.op.Unlock()

	rmCtx, cancel := context.WithTimeout(ctx, b.deleteTimeout)
	err := b.removeBlob(rmCtx, sha)
	cancel()

	s.op.Lock()
	defer s.op.Unlock()
	if err != nil {
		b.del.doubt[sha] = doubted{at: s.now(), was: was}
	}
	b.del.sha, b.del.done = "", nil
	close(done)
	return true, err
}

// busy returns a channel that is closed when the delete of one of blobs ends, or nil when none of them is being
// deleted. The caller holds op, has made the blobs in use, and waits without op.
func (b *bucket) busy(blobs map[string]bool) <-chan struct{} {
	if blobs[b.del.sha] {
		return b.del.done
	}
	return nil
}

// settle drops the doubt about the blobs a listing answers: one that is gone, one that was sent again since, and
// one that is still there long after its delete failed.
func (s *S3Store) settle(b *bucket, have map[string]ObjectInfo) {
	s.op.Lock()
	defer s.op.Unlock()
	for sha, d := range b.del.doubt {
		if o, ok := have[sha]; !ok || o.LastModified.After(d.was) || s.now().Sub(d.at) >= doubtTTL {
			delete(b.del.doubt, sha)
		}
	}
}

// doubtful returns the blobs of b that a plan has to ask for again, and a commit cannot rely on, listed or not.
func (s *S3Store) doubtful(b *bucket) map[string]bool {
	s.op.Lock()
	defer s.op.Unlock()
	out := make(map[string]bool, len(b.del.doubt))
	for sha := range b.del.doubt {
		out[sha] = true
	}
	return out
}

// unconfigured returns the name of a Storage that a record names and Hosting does not have, or "".
func (s *S3Store) unconfigured() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, info := range s.index {
		if name := storageName(info.AudioStorage); name != "" && s.audio[name] == nil {
			return name
		}
	}
	return ""
}

// blobsByBucket says in which bucket each blob of files belongs when their audio is in audio. A nil audio is a
// Storage that is not configured: its blobs are in no bucket that can be cleaned.
func (s *S3Store) blobsByBucket(into map[*bucket]map[string]bool, files []File, audio *bucket) {
	for _, f := range files {
		b := s.main
		if audioRe.MatchString(f.Path) {
			b = audio
		}
		if b == nil {
			continue
		}
		if into[b] == nil {
			into[b] = map[string]bool{}
		}
		into[b][f.SHA256] = true
	}
}

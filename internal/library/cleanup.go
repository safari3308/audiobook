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
	// doubtTTL is how long after a delete that failed a blob that is still listed stays in doubt: the Storage may
	// still carry the delete out. It is also how long after a start a delete of the process before may be running.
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
	// doubt holds when the delete of each blob failed that may still be carried out.
	doubt map[string]time.Time
}

// GC deletes blobs no manifest references that are older than gcGrace, in every Storage. It stops when ctx ends;
// stopping at any point is safe, because the next run lists the blobs again and finds what is left. The
// Storages are cleaned beside each other, and a call made while one is still busy does not wait for it.
func (s *S3Store) GC(ctx context.Context) error {
	defer s.retryRemoved(ctx)
	main := s.mainBucket()
	further := s.furtherBuckets()
	if len(further) == 0 {
		return main.gate.run(ctx, func() error { return s.cleanMain(ctx, main) })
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
				errs = append(errs, fmt.Errorf("storage %q: %w", b.getLabel(), err))
			}
		})
	}
	clean(main, func() error { return s.cleanMain(ctx, main) })
	for _, b := range further {
		clean(b, func() error { return s.cleanAudio(ctx, b) })
	}
	wg.Wait()
	return errors.Join(errs...)
}

// cleanAudio cleans one Audio Storage, if it carries the id of this Library and its own name. It takes none.
func (s *S3Store) cleanAudio(ctx context.Context, b *bucket) (err error) {
	if s.skipped > 0 { // a record that could not be read may name any Storage
		return nil
	}
	f, err := readLibraryID(ctx, b)
	switch {
	case errors.Is(err, ErrObjectNotFound): // never used, or not ours
		return s.forgetEmptied(ctx, b)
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
	removal, err := s.startRemoval(ctx, b)
	if err != nil {
		return err
	}
	listCtx, _, cancel := listContext(ctx, b.timeout, cleanListTotal)
	have, err := b.blobs(listCtx)
	cancel()
	if err != nil {
		return err
	}
	s.settle(b, have)
	defer func() {
		if ferr := s.finishRemoval(ctx, b, removal, have); err == nil {
			err = ferr
		}
	}()
	old := s.dueBlobs(have, removal)
	var firstErr error
	failed := 0 // deletes in a row
	for i, sha := range old {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !s.isCurrentBucket(b) {
			return nil
		}
		tried, err := s.removeAudio(ctx, b, sha)
		switch {
		case err != nil:
			if firstErr == nil {
				firstErr = err
			}
			if failed++; failed == gcMaxFailures {
				return fmt.Errorf("%d blobs left for the next run: %w", len(old)-i-1, firstErr)
			}
		case tried:
			delete(have, sha)
			failed = 0
		}
	}
	return firstErr
}

// forgetEmptied ends the removed entries of a bucket that has no library.json and, by a complete listing, no
// blobs: it was emptied or made anew, so nothing listed is left in it. Nothing is deleted.
func (s *S3Store) forgetEmptied(ctx context.Context, b *bucket) error {
	removal, err := s.startRemoval(ctx, b)
	if err != nil || len(removal.first) == 0 {
		return err
	}
	listCtx, _, cancel := listContext(ctx, b.timeout, cleanListTotal)
	have, err := b.blobs(listCtx)
	cancel()
	if err != nil || len(have) > 0 {
		return err
	}
	s.settle(b, have)
	return s.finishRemoval(ctx, b, removal, have)
}

// removeAudio deletes one blob of an Audio Storage unless something uses it, and says whether it tried. The blob
// is marked under op and deleted without it, so that no commit waits for the Storage; a plan that needs the
// blob waits for the delete (see busy).
func (s *S3Store) removeAudio(ctx context.Context, b *bucket, sha string) (bool, error) {
	if err := s.op.LockIdle(ctx); err != nil {
		return false, err
	}
	if !s.isCurrentBucket(b) || s.blobsInUse()[b][sha] {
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
		b.del.doubt[sha] = s.now()
	} else {
		s.forget(b, map[string]bool{sha: true})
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

// settle drops the doubt that is over: of a blob a listing no longer answers, and of one whose delete failed
// long ago. Nothing else says that a delete will not happen, not even that the blob was written since.
func (s *S3Store) settle(b *bucket, have map[string]ObjectInfo) {
	s.op.Lock()
	defer s.op.Unlock()
	s.settleLocked(b, have)
}

// settleLocked is settle for a caller that holds op.
func (s *S3Store) settleLocked(b *bucket, have map[string]ObjectInfo) {
	for sha, at := range b.del.doubt {
		if _, ok := have[sha]; !ok || s.now().Sub(at) >= doubtTTL {
			delete(b.del.doubt, sha)
		}
	}
}

// stillDeleting refuses a publish whose files in b include one that a delete may still remove: one in doubt,
// and, for a while after a start, one that the process before may have been deleting. That is any blob no
// record uses that the process before had listed as removed, and in an Audio Storage any that a cleanup would
// have taken for its age. have is what b lists, audio the Audio Storage of files.
func (s *S3Store) stillDeleting(b *bucket, have map[string]ObjectInfo, files []File, audio *bucket) error {
	s.op.Lock()
	defer s.op.Unlock()
	return s.stillDeletingLocked(b, have, files, audio)
}

// stillDeletingLocked is stillDeleting for a caller that holds op.
func (s *S3Store) stillDeletingLocked(b *bucket, have map[string]ObjectInfo, files []File, audio *bucket) error {
	main := s.mainBucket()
	recorded := s.recordedBlobs(b)
	justStarted := s.now().Sub(s.started) < doubtTTL
	for _, f := range files {
		if audioRe.MatchString(f.Path) && b != audio || !audioRe.MatchString(f.Path) && b != main {
			continue
		}
		_, doubt := b.del.doubt[f.SHA256]
		o, listed := have[f.SHA256]
		old := b != main && s.now().Sub(o.LastModified) >= gcGrace
		if doubt || justStarted && listed && !recorded[f.SHA256] && (s.inherited[storedBlob{b.name, f.SHA256}] || old) {
			return &StorageError{Storage: b.getLabel(), kind: ErrStillDeleting,
				reason: fmt.Sprintf("is still deleting files this book needs: try again in about %d minutes", int(doubtTTL.Minutes()))}
		}
	}
	return nil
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
	s.blobsByBucketWithMain(into, files, audio, s.mainBucket())
}

// blobsByBucketWithMain is blobsByBucket for a caller that already holds s.mu (passing s.main).
func (s *S3Store) blobsByBucketWithMain(into map[*bucket]map[string]bool, files []File, audio, main *bucket) {
	for _, f := range files {
		b := main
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

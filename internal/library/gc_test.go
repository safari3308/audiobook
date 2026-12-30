package library

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/storage"
)

// slowAPI is a bucket with a delay or a failure on each blob delete and a hook after each blob listing.
type slowAPI struct {
	*fakeAPI
	delay     atomic.Int64 // nanoseconds
	fail      func() error
	afterList func()
	deletes   atomic.Int64  // blob deletes started
	removing  chan struct{} // receives when a blob delete starts, if someone listens
}

func (a *slowAPI) Delete(ctx context.Context, key string) error {
	if strings.HasPrefix(key, blobPrefix) {
		a.deletes.Add(1)
		select {
		case a.removing <- struct{}{}:
		default:
		}
		if a.fail != nil {
			if err := a.fail(); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(a.delay.Load())):
		}
	}
	return a.fakeAPI.Delete(ctx, key)
}

func (a *slowAPI) List(ctx context.Context, prefix string, fn func([]storage.Object) error) error {
	err := a.fakeAPI.List(ctx, prefix, fn)
	if hook := a.afterList; prefix == blobPrefix && hook != nil {
		a.afterList = nil
		hook()
	}
	return err
}

func (a *slowAPI) blobCount() int {
	objs, _ := storage.ListAll(context.Background(), a.fakeAPI, blobPrefix)
	return len(objs)
}

// newSlowS3 returns a store with one published Book and n old blobs nothing references.
func newSlowS3(t *testing.T, n int) (*S3Store, *slowAPI, pkg) {
	t.Helper()
	api := &slowAPI{fakeAPI: newFake(), removing: make(chan struct{})}
	s, err := NewS3Store(api, 0)
	if err != nil {
		t.Fatal(err)
	}
	p := withMD5(newPkg("T", "a1", "a2"))
	publishS3(t, s, api.fakeAPI, p, false)
	api.now = time.Now().Add(-gcGrace - time.Hour)
	for i := range n {
		_ = api.Put(context.Background(), fmt.Sprintf("%s%064x", blobPrefix, i), []byte("o"), "")
	}
	return s, api, p
}

func requested(s *S3Store) bool {
	select {
	case <-s.GCRequested():
		return true
	default:
		return false
	}
}

func TestS3DeleteLeavesTheBlobsToGC(t *testing.T) {
	s, api, _ := newSlowS3(t, 100)
	api.fail = func() error { t.Error("Delete must not remove blobs"); return nil }
	if requested(s) {
		t.Fatal("nothing was unpublished yet")
	}
	if err := s.Delete(bookID); err != nil {
		t.Fatal(err)
	}
	if !requested(s) || requested(s) {
		t.Fatal("an unpublish must ask for one cleanup")
	}
	if err := s.Delete(bookID); !errors.Is(err, ErrNotFound) || requested(s) {
		t.Fatalf("second unpublish: %v", err)
	}
}

// A long cleanup finishes, and neither Commit nor Delete waits for all of it.
func TestS3CommitDoesNotWaitForAWholeGC(t *testing.T) {
	s, api, p := newSlowS3(t, 5000)
	api.delay.Store(int64(10 * time.Millisecond)) // 50 s in all, until both calls below have answered
	done := make(chan error, 1)
	go func() { done <- s.GC(context.Background()) }()
	<-api.removing
	if _, err := s.Commit(bookID, p.manifest, p.files, true, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(bookID); err != nil {
		t.Fatal(err)
	}
	if len(done) != 0 || api.blobCount() <= len(p.files) {
		t.Fatal("Commit and Delete waited for the whole cleanup")
	}
	api.delay.Store(0)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := api.blobCount(); n != len(p.files) { // unpublished after this cleanup listed them
		t.Fatalf("%d blobs left", n)
	}
	if !requested(s) {
		t.Fatal("an unpublish during a cleanup was lost")
	}
	if err := s.GC(context.Background()); err != nil || api.blobCount() != 0 {
		t.Fatalf("the next cleanup: %v, %d blobs", err, api.blobCount())
	}
}

// GC lists old, unreferenced blobs; a Commit then starts using them.
func TestS3GCKeepsBlobsCommittedAfterItsListing(t *testing.T) {
	s, api, p := newSlowS3(t, 10)
	if err := s.Delete(bookID); err != nil {
		t.Fatal(err)
	}
	for _, f := range p.files {
		api.modified[blobPrefix+f.SHA256] = api.now
	}
	api.afterList = func() {
		if _, err := s.Commit(bookID, p.manifest, p.files, false, ""); err != nil {
			t.Error(err)
		}
	}
	if err := s.GC(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, f := range p.files {
		if _, ok := api.objs[blobPrefix+f.SHA256]; !ok {
			t.Fatalf("a committed book lost the blob of %s", f.Path)
		}
	}
	if n := api.blobCount(); n != len(p.files) {
		t.Fatalf("%d blobs, want only those of the book", n)
	}
}

func TestS3GCStopsWithItsContextAndTheNextRunFinishes(t *testing.T) {
	s, api, p := newSlowS3(t, 20)
	api.delay.Store(int64(time.Hour))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.GC(ctx) }()
	<-api.removing
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("GC did not stop")
	}
	if n := api.blobCount(); n != len(p.files)+20 {
		t.Fatalf("%d blobs", n)
	}
	api.delay.Store(0)
	if err := s.GC(context.Background()); err != nil || api.blobCount() != len(p.files) {
		t.Fatalf("next run: %v, %d blobs", err, api.blobCount())
	}
}

func TestS3GCFailures(t *testing.T) {
	down := errors.New("bucket down")
	s, api, p := newSlowS3(t, 20)
	calls := 0
	api.fail = func() error { calls++; return down }
	if err := s.GC(context.Background()); !errors.Is(err, down) || calls != gcMaxFailures {
		t.Fatalf("%v after %d calls", err, calls)
	}
	// A single failure is reported but does not end the run.
	calls = 0
	api.fail = func() error {
		if calls++; calls == 3 {
			return down
		}
		return nil
	}
	if err := s.GC(context.Background()); !errors.Is(err, down) || api.blobCount() != len(p.files)+1 {
		t.Fatalf("%v, %d blobs", err, api.blobCount())
	}
	if err := s.GC(context.Background()); err != nil || api.blobCount() != len(p.files) {
		t.Fatalf("%v, %d blobs", err, api.blobCount())
	}
}

// Whoever waits goes before the next delete of a cleanup, not after another batch of them.
func TestS3CommitAndDeleteGoBeforeTheNextGCDelete(t *testing.T) {
	s, api, p := newSlowS3(t, 1000)
	api.delay.Store(int64(100 * time.Millisecond))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.GC(ctx) }()
	for name, call := range map[string]func() error{
		"commit": func() error { _, err := s.Commit(bookID, p.manifest, p.files, true, ""); return err },
		"delete": func() error {
			err := s.Delete(bookID)
			if _, cerr := s.Commit(bookID, p.manifest, p.files, true, ""); err == nil {
				err = cerr // published again for the next round
			}
			return err
		},
	} {
		for range 3 {
			<-api.removing
			before := api.deletes.Load()
			if err := call(); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			// The second call in "delete" may meet one more; one is allowed for a slow start of the call itself.
			if n := api.deletes.Load() - before; n > 2 {
				t.Errorf("%s waited for %d more deletes", name, n)
			}
		}
	}
	cancel()
	<-done
}

// Studio waits 30 s for an unpublish. A bucket that hangs on a delete must not use that up.
func TestS3DeleteAnswersWhileAGCDeleteHangs(t *testing.T) {
	t.Parallel()
	s, api, _ := newSlowS3(t, 10)
	api.delay.Store(int64(time.Hour))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.GC(ctx) }()
	<-api.removing
	began := time.Now()
	if err := s.Delete(bookID); err != nil {
		t.Fatal(err)
	}
	took := time.Since(began)
	t.Logf("unpublish took %v", took)
	if took > gcCallTimeout+3*time.Second || gcCallTimeout+unpublishTimeout > 20*time.Second {
		t.Fatal("too long")
	}
	cancel()
	<-done
}

// The author unpublishes a long, old Book and publishes it again while the cleanup runs.
func TestS3RepublishDuringGC(t *testing.T) {
	s, api, p := newSlowS3(t, 0)
	// More files than the small Book has, so that the cleanup is still busy with them.
	m, files := longPkg(301)
	for i := range files {
		body := []byte(files[i].Path)
		p.content[files[i].Path] = body
		files[i].Size = int64(len(body))
	}
	p.manifest, p.files = m, files
	p = withMD5(p)
	publishS3(t, s, api.fakeAPI, p, true)
	if err := s.Delete(bookID); err != nil {
		t.Fatal(err)
	}
	api.delay.Store(int64(2 * time.Millisecond))
	done := make(chan error, 1)
	go func() { done <- s.GC(context.Background()) }()
	for range 20 {
		<-api.removing
	}

	plan, err := s.Plan(bookID, p.files, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Need) == 0 || len(plan.Need) > 100 {
		t.Fatalf("need %d of %d files; the cleanup should be under way and the rest reused", len(plan.Need), len(p.files))
	}
	for _, path := range plan.Need {
		api.upload(t, p, path, plan.Uploads[path])
		time.Sleep(time.Millisecond) // the cleanup goes on
	}
	if _, err := s.Commit(bookID, p.manifest, p.files, false, ""); err != nil {
		t.Fatalf("the first commit must succeed: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for _, f := range p.files {
		if _, ok := api.objs[blobPrefix+f.SHA256]; !ok {
			t.Fatalf("lost the blob of %s", f.Path)
		}
	}
}

func TestS3PlanProtectsBlobsOnlyWhileItLasts(t *testing.T) {
	clock := time.Now()
	setup := func(t *testing.T) (*S3Store, *slowAPI, pkg) {
		s, api, p := newSlowS3(t, 0)
		s.now = func() time.Time { return clock }
		for k := range api.objs {
			api.modified[k] = clock.Add(-gcGrace - time.Hour)
		}
		return s, api, p
	}
	gc := func(t *testing.T, s *S3Store) {
		t.Helper()
		if err := s.GC(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	unpublished := func(t *testing.T) (*S3Store, *slowAPI, pkg) {
		s, api, p := setup(t)
		if err := s.Delete(bookID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Plan(bookID, p.files, false, ""); err != nil {
			t.Fatal(err)
		}
		return s, api, p
	}

	t.Run("expires", func(t *testing.T) {
		s, api, p := unpublished(t)
		s.now = func() time.Time { return clock.Add(uploadTTL) }
		gc(t, s)
		if n := api.blobCount(); n != len(p.files) {
			t.Fatalf("%d blobs while the upload URLs last", n)
		}
		s.now = func() time.Time { return clock.Add(planTTL) }
		gc(t, s)
		if n := api.blobCount(); n != 0 || len(s.plans) != 0 {
			t.Fatalf("%d blobs, %d plans after an abandoned plan", n, len(s.plans))
		}
	})
	t.Run("unpublish keeps it", func(t *testing.T) {
		s, api, p := setup(t)
		if _, err := s.Plan(bookID, p.files, true, ""); err != nil { // a publish that is still running
			t.Fatal(err)
		}
		if err := s.Delete(bookID); err != nil {
			t.Fatal(err)
		}
		gc(t, s)
		if n := api.blobCount(); n != len(p.files) {
			t.Fatalf("%d blobs while the publish runs", n)
		}
		s.now = func() time.Time { return clock.Add(planTTL) }
		gc(t, s)
		if n := api.blobCount(); n != 0 {
			t.Fatalf("%d blobs survived the unpublish", n)
		}
	})
	t.Run("commit drops it unless a newer plan needs more", func(t *testing.T) {
		s, _, p := unpublished(t)
		if _, err := s.Plan(bookID, withMD5(newPkg("T2", "a1", "CHANGED")).files, false, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Commit(bookID, p.manifest, p.files, false, ""); err != nil || len(s.plans) != 1 {
			t.Fatalf("%v, %d plans", err, len(s.plans))
		}
		if _, err := s.Plan(bookID, p.files, true, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Commit(bookID, p.manifest, p.files, true, ""); err != nil || len(s.plans) != 0 {
			t.Fatalf("%v, %d plans", err, len(s.plans))
		}
	})
}

// Shutdown must not wait for a Commit that holds the lock.
func TestS3GCWaitingForTheLockStopsWithItsContext(t *testing.T) {
	s, _, _ := newSlowS3(t, 5)
	s.op.Lock()
	defer s.op.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.GC(ctx) }()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("GC did not stop")
	}
}

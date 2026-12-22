package library

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// slowAPI is a bucket with a delay or a failure on each blob delete and a hook after each blob listing.
type slowAPI struct {
	*fakeAPI
	delay     atomic.Int64 // nanoseconds
	fail      func() error
	afterList func()
	removing  chan struct{} // receives when a blob delete starts, if someone listens
}

func (a *slowAPI) Remove(ctx context.Context, key string) error {
	if strings.HasPrefix(key, blobPrefix) {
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
	return a.fakeAPI.Remove(ctx, key)
}

func (a *slowAPI) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	out, err := a.fakeAPI.List(ctx, prefix)
	if hook := a.afterList; prefix == blobPrefix && hook != nil {
		a.afterList = nil
		hook()
	}
	return out, err
}

func (a *slowAPI) blobCount() int {
	objs, _ := a.fakeAPI.List(context.Background(), blobPrefix)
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
		_ = api.Put(context.Background(), fmt.Sprintf("%s%064x", blobPrefix, i), []byte("o"))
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

// A cleanup longer than gcHold finishes, and neither Commit nor Delete waits for all of it.
func TestS3CommitDoesNotWaitForAWholeGC(t *testing.T) {
	s, api, p := newSlowS3(t, 5000)
	api.delay.Store(int64(10 * time.Millisecond)) // 50 s in all, until both calls below have answered
	done := make(chan error, 1)
	go func() { done <- s.GC(context.Background()) }()
	<-api.removing
	if _, err := s.Commit(bookID, p.manifest, p.files, true); err != nil {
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
	if n := api.blobCount(); n != len(p.files) { // unpublished, but not old enough yet
		t.Fatalf("%d blobs left", n)
	}
	if !requested(s) {
		t.Fatal("an unpublish during a cleanup was lost")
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
		if _, err := s.Commit(bookID, p.manifest, p.files, false); err != nil {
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

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"

	"github.com/safari3308/audiobook/internal/library"
)

// slowStore is a store whose deletes answer as remove says. Calls it does not have would panic.
type slowStore struct {
	library.ObjectClient
	remove func(ctx context.Context, key string, attempt int) error

	mu       sync.Mutex
	objects  map[string]bool
	attempts map[string]int
	running  int
	atOnce   int
}

func (s *slowStore) Remove(ctx context.Context, key string) error {
	s.mu.Lock()
	s.attempts[key]++
	n := s.attempts[key]
	s.running++
	s.atOnce = max(s.atOnce, s.running)
	s.mu.Unlock()
	var err error
	if s.remove != nil {
		err = s.remove(ctx, key, n)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running--
	if err == nil {
		delete(s.objects, key)
	}
	return err
}

func (s *slowStore) List(context.Context, string) ([]library.ObjectInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []library.ObjectInfo
	for k := range s.objects {
		out = append(out, library.ObjectInfo{Key: k})
	}
	return out, nil
}

// cleanupOf has a spike that made n objects, with no pauses.
func cleanupOf(n int, remove func(ctx context.Context, key string, attempt int) error) (*spike, *slowStore, *bytes.Buffer) {
	store := &slowStore{remove: remove, objects: map[string]bool{}, attempts: map[string]int{}}
	out := &bytes.Buffer{}
	s := newSpike(store, library.S3Config{AccessKey: testAccess, SecretKey: testSecret, Bucket: testBucket}, testOrigin, 1, out)
	s.pace.retryPause = 0
	for i := range n {
		store.objects[s.key(strings.Repeat("k", i+1))] = true
	}
	return s, store, out
}

func TestCleanupRetriesASlowStore(t *testing.T) {
	for name, err := range map[string]error{
		"503":               minio.ErrorResponse{StatusCode: 503, Code: "SlowDown"},
		"transport timeout": os.ErrDeadlineExceeded,
		"attempt timed out": nil,
	} {
		t.Run(name, func(t *testing.T) {
			s, store, out := cleanupOf(6, func(ctx context.Context, _ string, attempt int) error {
				switch {
				case attempt > 2:
					return nil
				case err != nil:
					return err
				}
				<-ctx.Done()
				return ctx.Err()
			})
			s.pace.deleteTimeout = 5 * time.Millisecond
			s.cleanup(context.Background())
			if !s.ok || len(store.objects) != 0 || store.atOnce > s.pace.deleters {
				t.Fatalf("ok %v, %d left, %d at once:\n%s", s.ok, len(store.objects), store.atOnce, out)
			}
		})
	}
}

func TestCleanupDoesNotRetryWhatCannotHelp(t *testing.T) {
	for name, tt := range map[string]struct {
		err      error
		attempts int
	}{
		"refused":     {minio.ErrorResponse{StatusCode: 403, Code: "AccessDenied"}, 1},
		"plain":       {errors.New("broken"), 1},
		"always busy": {minio.ErrorResponse{StatusCode: 503, Code: "SlowDown"}, 5},
	} {
		s, store, out := cleanupOf(1, func(context.Context, string, int) error { return tt.err })
		s.cleanup(context.Background())
		for _, n := range store.attempts {
			if n != tt.attempts || s.ok || !strings.Contains(out.String(), "1 objects are still there") {
				t.Errorf("%s: %d attempts, ok %v:\n%s", name, n, s.ok, out)
			}
		}
	}
}

func TestCleanupHasNoLimitWhileDeletesSucceed(t *testing.T) {
	// Twenty deletes of 10 ms take longer than the stall limit allows any single pause.
	s, store, out := cleanupOf(20, func(context.Context, string, int) error {
		time.Sleep(10 * time.Millisecond)
		return nil
	})
	s.pace.deleters, s.pace.stall, s.pace.report = 1, 100*time.Millisecond, 0
	s.cleanup(context.Background())
	if !s.ok || len(store.objects) != 0 || !strings.Contains(out.String(), "deleted: 20 of 20") {
		t.Fatalf("ok %v, %d left:\n%s", s.ok, len(store.objects), out)
	}
}

func TestCleanupStopsWhenNothingIsDeleted(t *testing.T) {
	s, store, out := cleanupOf(9, func(ctx context.Context, _ string, _ int) error {
		<-ctx.Done()
		return ctx.Err()
	})
	s.pace.stall = 20 * time.Millisecond
	s.cleanup(context.Background())
	if s.ok || len(store.objects) != 9 || !strings.Contains(out.String(), "nothing was done for 20ms") {
		t.Fatalf("ok %v:\n%s", s.ok, out)
	}
}

func TestSecondInterruptEndsTheCleanup(t *testing.T) {
	signals := make(chan os.Signal)
	after := make(chan struct{})
	ctx, quit := interrupts(signals, func() { close(after) })
	signals <- os.Interrupt
	<-ctx.Done()
	if quit.Err() != nil {
		t.Fatal("one interrupt must leave the cleanup running")
	}
	started := make(chan struct{}, 9)
	s, _, out := cleanupOf(9, func(ctx context.Context, _ string, _ int) error {
		started <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	})
	done := make(chan struct{})
	go func() { s.cleanup(quit); close(done) }()
	<-started
	signals <- os.Interrupt
	<-done
	<-after
	if s.ok || !strings.Contains(out.String(), "interrupted before everything was deleted") || !strings.Contains(out.String(), "by hand") {
		t.Fatalf("ok %v:\n%s", s.ok, out)
	}
}

func TestProgressIsNotPrintedOften(t *testing.T) {
	s, _, out := cleanupOf(40, nil)
	clock := time.Unix(0, 0)
	var mu sync.Mutex
	// Each look at the clock is a second later.
	s.pace.now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		clock = clock.Add(time.Second)
		return clock
	}
	s.cleanup(context.Background())
	if n := strings.Count(out.String(), "deleted: "); n != 2 || !strings.Contains(out.String(), "deleted: 15 of 40 after 15s") {
		t.Fatalf("%d lines:\n%s", n, out)
	}
}

func TestStalledWritesSayWhy(t *testing.T) {
	var out bytes.Buffer
	store := &stuckWrites{}
	s := newSpike(store, library.S3Config{AccessKey: testAccess, SecretKey: testSecret}, testOrigin, 1, &out)
	s.pace.stall = 20 * time.Millisecond
	s.paging(context.Background())
	if s.ok || !strings.Contains(out.String(), "nothing was done for 20ms") {
		t.Fatalf("ok %v:\n%s", s.ok, out.String())
	}
}

type stuckWrites struct{ library.ObjectClient }

func (stuckWrites) Put(ctx context.Context, _ string, _ []byte) error {
	<-ctx.Done()
	return ctx.Err()
}

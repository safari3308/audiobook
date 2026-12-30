package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	"github.com/safari3308/audiobook/internal/library"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestRunStorageUsageAndValidation(t *testing.T) {
	ctx := context.Background()
	var out bytes.Buffer
	cases := map[string][]string{
		"no args":      {},
		"unknown":      {"sync"},
		"missing flag": {"migrate", "--from", "fs"},
		"bad kind":     {"migrate", "--from", "fs", "--to", "gcs"},
		"bad flag":     {"migrate", "--bogus"},
	}
	for name, args := range cases {
		if err := runStorage(ctx, args, env(nil), &out); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
	if err := runStorage(ctx, []string{"migrate", "--from", "FS", "--to", "fs"}, env(nil), &out); !errors.Is(err, library.ErrSameStorage) {
		t.Fatalf("same storage: %v", err)
	}
}

func TestRunStorageNeedsS3Settings(t *testing.T) {
	dir := t.TempDir()
	err := runStorage(context.Background(), []string{"migrate", "--from", "fs", "--to", "s3", "--data-dir", dir}, env(nil), &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "destination") || !strings.Contains(err.Error(), "AUDIOBOOK_S3_ENDPOINT") {
		t.Fatalf("%v", err)
	}
	err = runStorage(context.Background(), []string{"migrate", "--from", "s3", "--to", "fs", "--data-dir", dir}, env(map[string]string{"AUDIOBOOK_S3_SECRET_KEY": "shh"}), &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "source") || strings.Contains(err.Error(), "shh") {
		t.Fatalf("%v", err)
	}
}

func TestOpenStorageFS(t *testing.T) {
	st, err := openStorage(hostingcfg.Storage{Kind: hostingcfg.StorageFS}, t.TempDir())
	if err != nil || st.Stats().Kind != "fs" {
		t.Fatalf("%v", err)
	}
	if _, err := openStorage(hostingcfg.Storage{Kind: hostingcfg.StorageFS}, "/dev/null/x"); err == nil {
		t.Fatal("unwritable data dir")
	}
}

func TestGCLoopStopsWithContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	st, _ := openStorage(hostingcfg.Storage{Kind: hostingcfg.StorageFS}, t.TempDir())
	go func() { gcLoop(ctx, st); close(done) }()
	cancel()
	<-done
}

// gcStorage counts cleanups; each blocks until released or its context ends.
type gcStorage struct {
	library.Storage
	wanted  chan struct{}
	started chan struct{}
	release chan struct{}
}

func (g *gcStorage) GCRequested() <-chan struct{} { return g.wanted }

func (g *gcStorage) GC(ctx context.Context) error {
	g.started <- struct{}{}
	select {
	case <-g.release:
		return errors.New("logged, and the loop goes on")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestGCLoopAnswersRequestsAndStopsARunningCleanup(t *testing.T) {
	g := &gcStorage{wanted: make(chan struct{}, 1), started: make(chan struct{}), release: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { gcLoop(ctx, g); close(done) }()
	wait := func(what string, c <-chan struct{}) {
		t.Helper()
		select {
		case <-c:
		case <-time.After(5 * time.Second):
			t.Fatal(what)
		}
	}
	g.wanted <- struct{}{}
	wait("a request must start a cleanup", g.started)
	g.wanted <- struct{}{} // while the first one runs
	g.release <- struct{}{}
	wait("a request during a cleanup must start another", g.started)
	cancel()
	wait("the loop must stop during a cleanup", done)
}

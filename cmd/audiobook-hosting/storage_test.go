package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/auth"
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
	if err != nil || st.Stats().Kind != "folder" {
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

func TestStorageRootAndUploadSigner(t *testing.T) {
	if got := storageRoot(env(nil), "/srv/data"); got != "/srv/data/storage" {
		t.Fatalf("default root: %s", got)
	}
	if got := storageRoot(env(map[string]string{"AUDIOBOOK_STORAGE_ROOT": "/mnt/books"}), "/srv/data"); got != "/mnt/books" {
		t.Fatalf("env root: %s", got)
	}
	// No public URL and not dev mode -> nil signer.
	if s, err := buildUploadSigner(env(nil), nil, hostingcfg.Config{}, "0.0.0.0:8080"); err != nil || s != nil {
		t.Fatalf("empty: %v %v", s, err)
	}
	// Dev mode without OIDC uses bound listen address and ephemeral key.
	if s, err := buildUploadSigner(env(nil), nil, hostingcfg.Config{DevNoAuth: true}, "127.0.0.1:9999"); err != nil || s == nil {
		t.Fatalf("dev mode: %v %v", s, err)
	}
	// OIDC auth config provides PublicURL and SessionKey.
	ac := &auth.Config{PublicURL: "https://book.example.com", SessionKey: []byte("0123456789abcdef0123456789abcdef")}
	if s, err := buildUploadSigner(env(nil), ac, hostingcfg.Config{}, "0.0.0.0:8080"); err != nil || s == nil {
		t.Fatalf("oidc: %v %v", s, err)
	}
	// Short session key from env fails.
	if _, err := buildUploadSigner(env(map[string]string{
		"AUDIOBOOK_PUBLIC_URL":  "https://book.example.com",
		"AUDIOBOOK_SESSION_KEY": "short",
	}), nil, hostingcfg.Config{}, "0.0.0.0:8080"); err == nil {
		t.Fatal("expected error for short session key")
	}
}

func TestOpenHostingStorageMigratesLegacyFS(t *testing.T) {
	dir := t.TempDir()
	libDir := filepath.Join(dir, "library")
	legacy, err := library.NewStore(libDir)
	if err != nil {
		t.Fatal(err)
	}
	id := "111111111111"
	ch := "222222222222"
	files := []library.File{
		{Path: "chapters/" + ch + ".json", Size: 2, SHA256: "44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"},
		{Path: "audio/" + ch + "-01.m4a", Size: 2, SHA256: "44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"},
		{Path: "timing/" + ch + "-01.json", Size: 2, SHA256: "44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"},
	}
	for _, f := range files {
		if err := legacy.Put(id, f.Path, f.SHA256, strings.NewReader("{}")); err != nil {
			t.Fatal(err)
		}
	}
	m := library.Manifest{ID: id, Title: "Legacy", Language: "en", Chapters: []library.ChapterRef{{
		ID: ch, Title: "One", DurationSeconds: 1,
		Parts: []library.PartRef{{Index: 1, Audio: files[1].Path, Timing: files[2].Path, DurationSeconds: 1}},
	}}}
	if _, err := legacy.Commit(id, m, files, false, ""); err != nil {
		t.Fatal(err)
	}
	st, err := openHostingStorage(hostingcfg.Storage{Kind: hostingcfg.StorageFS}, dir, filepath.Join(dir, "storage"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := st.Get(id); err != nil || got.Title != "Legacy" {
		t.Fatalf("migrated book: %+v err=%v", got, err)
	}
	if _, err := os.Stat(libDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected legacy dir removed, err=%v", err)
	}
}

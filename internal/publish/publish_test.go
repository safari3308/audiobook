package publish

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/library"
)

func fastClient(url string) *Client {
	c := NewClient(url+"/", "tok")
	c.Sleep = func(context.Context, time.Duration) error { return nil }
	return c
}

func TestClientRetriesServerErrorsOnly(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case apiBase + "/books/aaaaaaaaaaaa/plan":
			if calls.Add(1) < 3 {
				w.WriteHeader(503)
				return
			}
			_, _ = w.Write([]byte(`{"exists":false,"need":["cover.png"]}`))
		case apiBase + "/books/bbbbbbbbbbbb/plan":
			calls.Add(1)
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":"bad files"}`))
		}
	}))
	defer srv.Close()
	c := fastClient(srv.URL)
	res, err := c.Plan(context.Background(), "aaaaaaaaaaaa", nil, false, "")
	if err != nil || len(res.Need) != 1 || calls.Load() != 3 {
		t.Fatalf("%+v %v calls=%d", res, err, calls.Load())
	}
	calls.Store(0)
	_, err = c.Plan(context.Background(), "bbbbbbbbbbbb", nil, false, "")
	if err == nil || !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "bad files") || calls.Load() != 1 {
		t.Fatalf("%v calls=%d", err, calls.Load())
	}
	if c.Target() != strings.TrimPrefix(srv.URL, "http://") {
		t.Fatalf("target = %q", c.Target())
	}
	if (&Client{base: "://bad"}).Target() != "" {
		t.Fatal("bad base")
	}
}

func TestClientPlanExistsAndUnpublish(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/plan"):
			w.WriteHeader(409)
			_, _ = w.Write([]byte(`{"error":"x","existing":{"id":"a","title":"T"}}`))
		case strings.HasSuffix(r.URL.Path, "/commit"):
			w.WriteHeader(409)
			_, _ = w.Write([]byte(`{"error":"missing file"}`))
		case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "gone"):
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		default:
			w.WriteHeader(204)
		}
	}))
	defer srv.Close()
	c := fastClient(srv.URL)
	_, err := c.Plan(context.Background(), "aaaaaaaaaaaa", nil, false, "")
	var ex *ExistsError
	if !errors.As(err, &ex) || ex.Existing.Title != "T" || ex.Error() == "" {
		t.Fatalf("%v", err)
	}
	if _, err := c.Commit(context.Background(), "aaaaaaaaaaaa", library.Manifest{}, nil, false, ""); err == nil || !strings.Contains(err.Error(), "missing file") {
		t.Fatalf("commit conflict: %v", err)
	}
	if err := c.Unpublish(context.Background(), "aaaaaaaaaaaa"); err != nil {
		t.Fatal(err)
	}
	if err := c.Unpublish(context.Background(), "gone"); err != nil {
		t.Fatalf("404 counts as done: %v", err)
	}
}

func TestUploadErrorsAndCancel(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "f")
	_ = os.WriteFile(f, []byte("data"), 0o600)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(500)
		_, _ = w.Write([]byte(strings.Repeat("x", 5000)))
	}))
	defer srv.Close()
	c := fastClient(srv.URL)
	err := c.Upload(context.Background(), "aaaaaaaaaaaa", "cover.png", f, "h", 4, nil)
	if err == nil || calls.Load() != 3 || len(err.Error()) > 700 {
		t.Fatalf("calls=%d err=%v", calls.Load(), err)
	}
	if err := c.Upload(context.Background(), "aaaaaaaaaaaa", "cover.png", filepath.Join(dir, "missing"), "h", 4, nil); err == nil {
		t.Fatal("missing file must fail")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Upload(ctx, "aaaaaaaaaaaa", "cover.png", f, "h", 4, nil); err == nil {
		t.Fatal("cancelled context must fail")
	}
	down := fastClient("http://127.0.0.1:1")
	if _, err := down.Plan(context.Background(), "aaaaaaaaaaaa", nil, false, ""); err == nil {
		t.Fatal("unreachable host must fail")
	}
	real := NewClient(srv.URL, "t")
	if err := real.Sleep(context.Background(), time.Millisecond); err != nil {
		t.Fatal(err)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	cancel2()
	if err := real.Sleep(ctx2, time.Hour); err == nil {
		t.Fatal("sleep must stop on cancel")
	}
}

func TestStateFile(t *testing.T) {
	dir := t.TempDir()
	if s, err := LoadState(dir); s != nil || err != nil {
		t.Fatalf("%v %v", s, err)
	}
	want := State{Target: "h", PublishedAt: time.Unix(5, 0).UTC(), Digest: "d"}
	if err := SaveState(dir, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadState(dir)
	if err != nil || got.Digest != "d" || got.Target != "h" {
		t.Fatalf("%+v %v", got, err)
	}
	if st, _ := os.Stat(statePath(dir)); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
	if err := ClearState(dir); err != nil {
		t.Fatal(err)
	}
	if err := ClearState(dir); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(statePath(dir), []byte("{"), 0o600)
	if _, err := LoadState(dir); err == nil {
		t.Fatal("corrupt state")
	}
	if err := SaveState(filepath.Join(dir, "nope"), want); err == nil {
		t.Fatal("unwritable dir")
	}
}

func TestPackageDigestAndHash(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "a")
	_ = os.WriteFile(f, []byte("abc"), 0o600)
	p := &Package{paths: map[string]string{"cover.png": f}, mtimes: map[string]int64{"cover.png": 1},
		Files: []library.File{{Path: "cover.png", Size: 3}}}
	d1 := p.Digest()
	p.mtimes["cover.png"] = 2
	if p.Digest() == d1 {
		t.Fatal("digest must follow mtime")
	}
	if err := p.HashFiles(context.Background()); err != nil || !library.ValidHash(p.Files[0].SHA256) {
		t.Fatalf("%v %+v", err, p.Files)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := p.HashFiles(ctx); err == nil {
		t.Fatal("cancelled")
	}
	p.paths["cover.png"] = filepath.Join(dir, "missing")
	if err := p.HashFiles(context.Background()); err == nil {
		t.Fatal("missing file")
	}
	if p.AbsPath("nope") != "" {
		t.Fatal("unknown path")
	}
	if _, err := p.add(dir, "notes.txt"); !errors.Is(err, ErrNotReady) {
		t.Fatalf("disallowed path: %v", err)
	}
	if _, err := p.add(dir, "cover.png"); !errors.Is(err, ErrNotReady) {
		t.Fatalf("missing: %v", err)
	}
}

func TestDirectUploadSkipsPublishToken(t *testing.T) {
	var gotAuth, gotChecksum string
	var puts atomic.Int32
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		puts.Add(1)
		gotAuth, gotChecksum = r.Header.Get("Authorization"), r.Header.Get("x-amz-checksum-sha256")
		if r.URL.Path == "/flaky" && puts.Load() < 2 {
			w.WriteHeader(503)
			return
		}
		if r.URL.Path == "/denied" {
			w.WriteHeader(403)
		}
	}))
	defer store.Close()
	dir := t.TempDir()
	f := filepath.Join(dir, "f")
	_ = os.WriteFile(f, []byte("data"), 0o600)
	c := fastClient("https://hosting.example.com")

	up := &library.Upload{URL: store.URL + "/ok?sig=s", Headers: map[string]string{"x-amz-checksum-sha256": "abc"}}
	if err := c.Upload(context.Background(), "aaaaaaaaaaaa", "cover.png", f, "h", 4, up); err != nil || gotAuth != "" || gotChecksum != "abc" {
		t.Fatalf("%v auth=%q checksum=%q", err, gotAuth, gotChecksum)
	}
	puts.Store(0)
	flaky := &library.Upload{URL: store.URL + "/flaky"}
	if err := c.Upload(context.Background(), "aaaaaaaaaaaa", "cover.png", f, "h", 4, flaky); err != nil || puts.Load() != 2 {
		t.Fatalf("flaky: %v puts=%d", err, puts.Load())
	}
	puts.Store(0)
	if err := c.Upload(context.Background(), "aaaaaaaaaaaa", "cover.png", f, "h", 4, &library.Upload{URL: store.URL + "/denied"}); err == nil || puts.Load() != 1 {
		t.Fatalf("4xx must not retry: %v puts=%d", err, puts.Load())
	}
	puts.Store(0)
	err := c.Upload(context.Background(), "aaaaaaaaaaaa", "cover.png", f, "h", 4, &library.Upload{URL: "http://bucket.example.com/x?sig=s"})
	if !errors.Is(err, library.ErrBadUploadURL) || puts.Load() != 0 {
		t.Fatalf("insecure URL: %v", err)
	}
}

func TestHashFilesComputesMD5(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "a")
	_ = os.WriteFile(f, []byte("abc"), 0o600)
	p := &Package{paths: map[string]string{"cover.png": f}, mtimes: map[string]int64{}, Files: []library.File{{Path: "cover.png", Size: 3}}}
	if err := p.HashFiles(context.Background()); err != nil || p.Files[0].MD5 != "900150983cd24fb0d6963f7d28e17f72" {
		t.Fatalf("%v %+v", err, p.Files[0])
	}
}

func TestUploadBytes(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 16)
		n, _ := r.Body.Read(b)
		got = string(b[:n])
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	c := fastClient(srv.URL)
	if err := c.UploadBytes(context.Background(), "aaaaaaaaaaaa", "chapters/bbbbbbbbbbbb.json", []byte("hello"), "sha", 5, nil); err != nil {
		t.Fatalf("UploadBytes: %v", err)
	}
	if got != "hello" {
		t.Fatalf("body = %q, want hello", got)
	}
}

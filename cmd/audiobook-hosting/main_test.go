package main

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func noEnv(string) string { return "" }

func TestRunRejectsBadConfig(t *testing.T) {
	err := run(context.Background(), []string{"--mode", "nope"}, noEnv, io.Discard, nil)
	if err == nil || !strings.Contains(err.Error(), "unknown mode") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunRefusesStudioMode(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		env  func(string) string
	}{
		{"flag", []string{"--mode", "studio"}, noEnv},
		{"env", nil, func(k string) string {
			if k == "AUDIOBOOK_MODE" {
				return "studio"
			}
			return ""
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := run(context.Background(), tc.args, tc.env, io.Discard, nil)
			if err == nil || !strings.Contains(err.Error(), "Studio is now a program of its own: audiobook") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestRunRefusesStudioCommands(t *testing.T) {
	for _, cmd := range []string{"setup", "tts", "backup", "restore"} {
		err := run(context.Background(), []string{cmd}, noEnv, io.Discard, nil)
		if err == nil || !strings.Contains(err.Error(), "audiobook") || !strings.Contains(err.Error(), cmd) {
			t.Errorf("%s: err = %v", cmd, err)
		}
	}
}

func TestRunDataDirFailure(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := run(context.Background(),
		[]string{"--addr", "127.0.0.1:0", "--data-dir", filepath.Join(file, "x")},
		noEnv, io.Discard, nil)
	if err == nil || !strings.Contains(err.Error(), "data dir") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunListenFailure(t *testing.T) {
	err := run(context.Background(),
		[]string{"--addr", "127.0.0.1:99999", "--data-dir", t.TempDir()},
		noEnv, io.Discard, nil)
	if err == nil || !strings.Contains(err.Error(), "listen") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunRejectsBadSignInConfig(t *testing.T) {
	err := run(context.Background(), []string{"--addr", "127.0.0.1:0", "--data-dir", t.TempDir()},
		func(k string) string {
			if k == "AUDIOBOOK_OIDC_ISSUER" {
				return "https://id.example.com"
			}
			return ""
		}, io.Discard, nil)
	if err == nil || !strings.Contains(err.Error(), "AUDIOBOOK_OIDC_CLIENT_ID") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunWarnsWhenSignInIsMissing(t *testing.T) {
	out := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"--addr", "127.0.0.1:0", "--data-dir", t.TempDir()}, noEnv, out, nil)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(out.String(), "listening") {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "sign-in is not configured") {
		t.Fatalf("no warning in %q", out.String())
	}
}

func TestHostingCreatesTheProgressDatabase(t *testing.T) {
	dir := t.TempDir()
	out := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"--addr", "127.0.0.1:0", "--data-dir", dir}, noEnv, out, nil)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(out.String(), "listening") {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "app.db")); err != nil {
		t.Fatalf("app.db: %v", err)
	}
	// The other tables of app.db are made at start.
	db, err := sql.Open("sqlite", filepath.Join(dir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var tables int
	if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name IN ('progress', 'studio_tokens', 'bookmarks')").Scan(&tables); err != nil || tables != 3 {
		t.Fatalf("tables = %d %v", tables, err)
	}
}

func TestRunServesAndShutsDown(t *testing.T) {
	out := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- run(ctx,
			[]string{"--addr", "127.0.0.1:0", "--data-dir", t.TempDir()},
			noEnv, out, fstest.MapFS{"index.html": {Data: []byte("<html></html>")}})
	}()

	re := regexp.MustCompile(`listening on (\S+)`)
	var addr string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if m := re.FindStringSubmatch(out.String()); m != nil {
			addr = m[1]
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if addr == "" {
		cancel()
		t.Fatalf("server did not report its address; output %q", out.String())
	}

	resp, err := http.Get("http://" + addr + "/api/info")
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"mode":"hosting"`) {
		cancel()
		t.Fatalf("info = %d %s", resp.StatusCode, body)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not return after cancel")
	}
}

func TestRunShutsDownCleanlyWithOpenAdminSSE(t *testing.T) {
	out := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	env := func(k string) string {
		if k == "AUDIOBOOK_DEV_NO_AUTH" {
			return "true"
		}
		return ""
	}
	go func() {
		done <- run(ctx, []string{"--addr", "127.0.0.1:0", "--data-dir", t.TempDir()}, env, out, nil)
	}()

	re := regexp.MustCompile(`listening on (127\.0\.0\.1:\d+)`)
	var addr string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if m := re.FindStringSubmatch(out.String()); m != nil {
			addr = m[1]
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if addr == "" {
		cancel()
		t.Fatalf("server did not report its address; output %q", out.String())
	}

	req, err := http.NewRequest(http.MethodGet, "http://"+addr+"/api/admin/events", nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		cancel()
		t.Fatalf("sse = %d %v", resp.StatusCode, resp.Header)
	}

	// Cancel server context while the SSE stream is still open; shutdown must succeed immediately.
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run returned error with open SSE stream: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("run did not shut down promptly with open SSE stream")
	}
}

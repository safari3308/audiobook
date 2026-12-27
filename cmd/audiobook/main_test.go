package main

import (
	"bufio"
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

	"github.com/safari3308/audiobook/internal/version"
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

func TestRunDataDirFailure(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	if err := writeFile(file); err != nil {
		t.Fatal(err)
	}
	err := run(context.Background(),
		[]string{"--mode", "hosting", "--addr", "127.0.0.1:0", "--data-dir", filepath.Join(file, "x")},
		noEnv, io.Discard, nil)
	if err == nil || !strings.Contains(err.Error(), "data dir") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunListenFailure(t *testing.T) {
	err := run(context.Background(),
		[]string{"--mode", "hosting", "--addr", "127.0.0.1:99999", "--data-dir", t.TempDir()},
		noEnv, io.Discard, nil)
	if err == nil || !strings.Contains(err.Error(), "listen") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunWarnsWhenStudioIsOnTheNetwork(t *testing.T) {
	out := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"--mode", "studio", "--addr", "0.0.0.0:0", "--data-dir", t.TempDir()},
			func(k string) string {
				if k == "AUDIOBOOK_ALLOW_INSECURE_LAN" {
					return "true"
				}
				return ""
			}, out, nil)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(out.String(), "warning") {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "warning: Studio is reachable from the network") {
		t.Fatalf("no warning in %q", out.String())
	}
}

func TestRunServesAndShutsDown(t *testing.T) {
	out := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- run(ctx,
			[]string{"--mode", "studio", "--addr", "127.0.0.1:0", "--data-dir", t.TempDir()},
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

	// The Console starts with the start of Studio, and an open stream does not hold Shutdown back.
	stream, err := http.Get("http://" + addr + "/api/studio/events")
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	var seen strings.Builder
	for br := bufio.NewReader(stream.Body); !strings.Contains(seen.String(), "studio-started"); {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("stream: %v after %q", err, seen.String())
		}
		seen.WriteString(line)
	}
	if !strings.Contains(seen.String(), `"source":"studio"`) || !strings.Contains(seen.String(), version.Version) {
		t.Fatalf("stream = %q", seen.String())
	}

	resp, err := http.Get("http://" + addr + "/api/info")
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"mode":"studio"`) {
		cancel()
		t.Fatalf("info = %d %s", resp.StatusCode, body)
	}

	// The served handler checks who is asking (spec 028).
	req, err := http.NewRequest(http.MethodGet, "http://"+addr+"/api/info", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "studio.example.com"
	refused, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	_ = refused.Body.Close()
	if refused.StatusCode != http.StatusForbidden {
		t.Fatalf("public name = %d", refused.StatusCode)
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

func TestRunRejectsBadSignInConfig(t *testing.T) {
	err := run(context.Background(), []string{"--mode", "hosting", "--addr", "127.0.0.1:0", "--data-dir", t.TempDir()},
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
		done <- run(ctx, []string{"--mode", "hosting", "--addr", "127.0.0.1:0", "--data-dir", t.TempDir()}, noEnv, out, nil)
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
		done <- run(ctx, []string{"--mode", "hosting", "--addr", "127.0.0.1:0", "--data-dir", dir}, noEnv, out, nil)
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

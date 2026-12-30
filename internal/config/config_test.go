package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckMode(t *testing.T) {
	for _, m := range []string{"", "studio", " Studio "} {
		if err := CheckMode(m, "studio", "hosting", "use hosting"); err != nil {
			t.Errorf("CheckMode(%q) = %v", m, err)
		}
	}
	if err := CheckMode("hosting", "studio", "hosting", "use hosting"); err == nil || err.Error() != "use hosting" {
		t.Fatalf("other mode error = %v", err)
	}
	if err := CheckMode("both", "studio", "hosting", "use hosting"); err == nil || !strings.Contains(err.Error(), "unknown mode") {
		t.Fatalf("unknown mode error = %v", err)
	}
}

func TestPeekMode(t *testing.T) {
	if got := PeekMode(nil, func(string) string { return "" }); got != "" {
		t.Fatalf("empty = %q", got)
	}
	if got := PeekMode(nil, func(k string) string {
		if k == "AUDIOBOOK_MODE" {
			return " Hosting "
		}
		return ""
	}); got != "hosting" {
		t.Fatalf("env = %q", got)
	}
	if got := PeekMode([]string{"--mode", "studio"}, func(string) string { return "hosting" }); got != "studio" {
		t.Fatalf("flag beats env = %q", got)
	}
}

func TestIsLoopback(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:1": true, "[::1]:1": true, "localhost:1": true,
		"0.0.0.0:1": false, ":1": false, "10.0.0.1:1": false, "bad": false,
	} {
		if got := IsLoopback(addr); got != want {
			t.Errorf("IsLoopback(%q) = %v, want %v", addr, got, want)
		}
	}
}

func TestEnsureDataDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	if err := EnsureDataDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := EnsureDataDir(dir); err != nil {
		t.Fatalf("second call must be idempotent: %v", err)
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		t.Fatalf("data dir missing: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Fatalf("permissions = %o, want 700", perm)
	}
}

func TestEnsureDataDirFailure(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := EnsureDataDir(filepath.Join(file, "child")); err == nil {
		t.Fatal("expected error when the parent is a file")
	}
}

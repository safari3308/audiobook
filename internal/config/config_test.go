package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	cases := []struct {
		name string
		args []string
		env  map[string]string
		want Config
	}{
		{"studio flag", []string{"--mode", "studio"}, nil,
			Config{Mode: ModeStudio, Addr: "127.0.0.1:9393", DataDir: "./data"}},
		{"hosting flag", []string{"--mode", "hosting"}, nil,
			Config{Mode: ModeHosting, Addr: "0.0.0.0:8080", DataDir: "./data"}},
		{"mode from env, case-insensitive", nil, map[string]string{"AUDIOBOOK_MODE": " Hosting "},
			Config{Mode: ModeHosting, Addr: "0.0.0.0:8080", DataDir: "./data"}},
		{"flag beats env", []string{"--mode", "studio"}, map[string]string{"AUDIOBOOK_MODE": "hosting"},
			Config{Mode: ModeStudio, Addr: "127.0.0.1:9393", DataDir: "./data"}},
		{"addr and data dir from env", []string{"--mode", "hosting"},
			map[string]string{"AUDIOBOOK_ADDR": ":9000", "AUDIOBOOK_DATA_DIR": "/srv/books"},
			Config{Mode: ModeHosting, Addr: ":9000", DataDir: "/srv/books"}},
		{"addr and data dir flags", []string{"--mode", "studio", "--addr", "localhost:1234", "--data-dir", "/tmp/x"},
			map[string]string{"AUDIOBOOK_ADDR": "0.0.0.0:1", "AUDIOBOOK_DATA_DIR": "/nope"},
			Config{Mode: ModeStudio, Addr: "localhost:1234", DataDir: "/tmp/x"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Load(tc.args, env(tc.env))
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			tc.want.TTSURL = "http://127.0.0.1:8000"
			if got != tc.want {
				t.Fatalf("Load() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestLoadErrors(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		env     map[string]string
		wantErr string
	}{
		{"missing mode", nil, nil, "mode is required"},
		{"unknown mode", []string{"--mode", "both"}, nil, "unknown mode"},
		{"bad flag", []string{"--nope"}, nil, "parse flags"},
		{"bad addr", []string{"--mode", "hosting", "--addr", "no-port"}, nil, "invalid listen address"},
		{"studio on all interfaces", []string{"--mode", "studio", "--addr", "0.0.0.0:9393"}, nil, "loopback"},
		{"studio on empty host", []string{"--mode", "studio", "--addr", ":9393"}, nil, "loopback"},
		{"studio on LAN ip", []string{"--mode", "studio", "--addr", "192.168.1.5:9393"}, nil, "loopback"},
		{"studio on unparsable host", []string{"--mode", "studio", "--addr", "example.com:9393"}, nil, "loopback"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(tc.args, env(tc.env))
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Load() error = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestStudioLoopbackVariants(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:1", "[::1]:1", "localhost:1", "LOCALHOST:1"} {
		if _, err := Load([]string{"--mode", "studio", "--addr", addr}, env(nil)); err != nil {
			t.Errorf("addr %q rejected: %v", addr, err)
		}
	}
}

func TestStudioInsecureLANOverride(t *testing.T) {
	got, err := Load([]string{"--mode", "studio", "--addr", "0.0.0.0:9393"},
		env(map[string]string{"AUDIOBOOK_ALLOW_INSECURE_LAN": "TRUE"}))
	if err != nil || got.Addr != "0.0.0.0:9393" {
		t.Fatalf("override not honoured: %+v, %v", got, err)
	}
	// Hosting never needs the override.
	if _, err := Load([]string{"--mode", "hosting", "--addr", "0.0.0.0:80"}, env(nil)); err != nil {
		t.Fatalf("hosting rejected: %v", err)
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
	c := Config{DataDir: dir}
	if err := c.EnsureDataDir(); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureDataDir(); err != nil {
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
	c := Config{DataDir: filepath.Join(file, "child")}
	if err := c.EnsureDataDir(); err == nil {
		t.Fatal("expected error when the parent is a file")
	}
}

func TestTTSSettings(t *testing.T) {
	cfg, err := Load([]string{"--mode", "studio"}, func(k string) string { return map[string]string{"AUDIOBOOK_TTS_TOKEN": "tok"}[k] })
	if err != nil || cfg.TTSURL != "http://127.0.0.1:8000" || cfg.TTSToken != "tok" {
		t.Fatalf("%+v %v", cfg, err)
	}
	cfg, err = Load([]string{"--mode", "studio"}, func(k string) string {
		return map[string]string{"AUDIOBOOK_TTS_URL": "https://tts.example.com/"}[k]
	})
	if err != nil || cfg.TTSURL != "https://tts.example.com" {
		t.Fatalf("%+v %v", cfg, err)
	}
	for _, bad := range []string{"ftp://x", "not a url", "http://"} {
		_, err := Load([]string{"--mode", "studio"}, func(k string) string { return map[string]string{"AUDIOBOOK_TTS_URL": bad}[k] })
		if err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

func TestPublishSettings(t *testing.T) {
	get := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cfg, err := Load([]string{"--mode", "studio"}, get(map[string]string{
		"AUDIOBOOK_PUBLISH_URL": "https://books.example.com/", "AUDIOBOOK_PUBLISH_TOKEN": "tok",
	}))
	if err != nil || cfg.PublishURL != "https://books.example.com" || cfg.PublishToken != "tok" {
		t.Fatalf("%+v %v", cfg, err)
	}
	for _, ok := range []string{"http://localhost:8080", "http://127.0.0.1:8080", "http://localhost"} {
		if _, err := Load([]string{"--mode", "studio"}, get(map[string]string{"AUDIOBOOK_PUBLISH_URL": ok})); err != nil {
			t.Errorf("%s must be allowed: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://books.example.com", "ftp://x", "https://user:pw@books.example.com", "not a url", "https://"} {
		_, err := Load([]string{"--mode", "studio"}, get(map[string]string{"AUDIOBOOK_PUBLISH_URL": bad}))
		if err == nil || strings.Contains(err.Error(), "pw@") {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
	// Hosting does not validate the Studio-side URL.
	if _, err := Load([]string{"--mode", "hosting"}, get(map[string]string{"AUDIOBOOK_PUBLISH_URL": "http://x.example.com"})); err != nil {
		t.Fatal(err)
	}
	cfg, _ = Load([]string{"--mode", "hosting"}, get(map[string]string{"AUDIOBOOK_PUBLISH_TOKEN": "t"}))
	if cfg.PublishToken != "t" {
		t.Fatal("hosting token")
	}
}

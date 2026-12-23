package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// testHome stands for the home folder, so that no test reaches the real one.
var testHome string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "config-home-")
	if err != nil {
		panic(err)
	}
	testHome = dir
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// env is an environment with m, and testHome as the home folder unless m names one.
func env(m map[string]string) func(string) string {
	return func(k string) string {
		if v, ok := m[k]; ok {
			return v
		}
		if k == "HOME" || k == "USERPROFILE" {
			return testHome
		}
		return ""
	}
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
			if tc.want.Mode == ModeStudio {
				tc.want.SettingsFile = SettingsPath(testHome)
				if tc.want.DataDir == "./data" {
					tc.want.DataDir = DefaultDataDir(testHome)
				}
			}
			got, err := Load(tc.args, env(tc.env))
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			tc.want.TTSURL = "http://127.0.0.1:8000"
			if tc.want.Mode == ModeStudio {
				tc.want.TTSAPI = "audiobook"
			}
			if tc.want.Mode == ModeHosting {
				tc.want.Storage = Storage{Kind: StorageFS}
			}
			if !reflect.DeepEqual(got, tc.want) {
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
		{"stray argument", []string{"--mode", "studio", "setpu"}, nil, "unexpected argument"},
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
	if !got.AllowInsecureLAN {
		t.Fatal("the override is not kept for the request check")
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
	cfg, err := Load([]string{"--mode", "studio"}, env(map[string]string{"AUDIOBOOK_TTS_TOKEN": "tok"}))
	if err != nil || cfg.TTSURL != "http://127.0.0.1:8000" || cfg.TTSToken != "tok" {
		t.Fatalf("%+v %v", cfg, err)
	}
	cfg, err = Load([]string{"--mode", "studio"}, env(map[string]string{"AUDIOBOOK_TTS_URL": "https://tts.example.com/"}))
	if err != nil || cfg.TTSURL != "https://tts.example.com" {
		t.Fatalf("%+v %v", cfg, err)
	}
	for _, bad := range []string{"ftp://x", "not a url", "http://"} {
		_, err := Load([]string{"--mode", "studio"}, env(map[string]string{"AUDIOBOOK_TTS_URL": bad}))
		if err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

func TestPublishSettings(t *testing.T) {
	get := env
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

func TestLoadStorage(t *testing.T) {
	get := env
	if st, err := LoadStorage(get(nil)); err != nil || st.Kind != StorageFS {
		t.Fatalf("default = %+v %v", st, err)
	}
	full := map[string]string{
		"AUDIOBOOK_STORAGE": " S3 ", "AUDIOBOOK_S3_ENDPOINT": "ns.compat.objectstorage.ap-singapore-1.oraclecloud.com",
		"AUDIOBOOK_S3_REGION": "ap-singapore-1", "AUDIOBOOK_S3_BUCKET": "audiobook-library",
		"AUDIOBOOK_S3_ACCESS_KEY": "AK", "AUDIOBOOK_S3_SECRET_KEY": "super-secret", "AUDIOBOOK_S3_REQUEST_WARN": "40000",
	}
	st, err := LoadStorage(get(full))
	if err != nil || st.Kind != StorageS3 || st.RequestWarn != 40000 || st.Bucket != "audiobook-library" {
		t.Fatalf("%+v %v", st, err)
	}
	cfg, err := Load([]string{"--mode", "hosting"}, get(full))
	if err != nil || cfg.Storage.Kind != StorageS3 {
		t.Fatalf("%+v %v", cfg, err)
	}
	// Studio ignores the Hosting-only storage settings.
	if cfg, err := Load([]string{"--mode", "studio"}, get(map[string]string{"AUDIOBOOK_STORAGE": "bogus"})); err != nil || cfg.Storage.Kind != "" {
		t.Fatalf("studio: %+v %v", cfg, err)
	}

	bad := func(mut func(m map[string]string)) error {
		m := map[string]string{}
		for k, v := range full {
			m[k] = v
		}
		mut(m)
		_, err := LoadStorage(get(m))
		return err
	}
	for name, mut := range map[string]func(map[string]string){
		"unknown kind":  func(m map[string]string) { m["AUDIOBOOK_STORAGE"] = "gcs" },
		"no endpoint":   func(m map[string]string) { delete(m, "AUDIOBOOK_S3_ENDPOINT") },
		"no region":     func(m map[string]string) { delete(m, "AUDIOBOOK_S3_REGION") },
		"no bucket":     func(m map[string]string) { delete(m, "AUDIOBOOK_S3_BUCKET") },
		"no access":     func(m map[string]string) { delete(m, "AUDIOBOOK_S3_ACCESS_KEY") },
		"no secret":     func(m map[string]string) { delete(m, "AUDIOBOOK_S3_SECRET_KEY") },
		"scheme":        func(m map[string]string) { m["AUDIOBOOK_S3_ENDPOINT"] = "https://ns.example.com" },
		"path":          func(m map[string]string) { m["AUDIOBOOK_S3_ENDPOINT"] = "ns.example.com/x" },
		"warn text":     func(m map[string]string) { m["AUDIOBOOK_S3_REQUEST_WARN"] = "many" },
		"warn negative": func(m map[string]string) { m["AUDIOBOOK_S3_REQUEST_WARN"] = "-1" },
	} {
		if err := bad(mut); err == nil || strings.Contains(err.Error(), "super-secret") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestDevNoAuthOnlyOnLoopbackHosting(t *testing.T) {
	get := env
	on := map[string]string{"AUDIOBOOK_DEV_NO_AUTH": "true"}
	if cfg, err := Load([]string{"--mode", "hosting", "--addr", "127.0.0.1:8080"}, get(on)); err != nil || !cfg.DevNoAuth {
		t.Fatalf("%+v %v", cfg, err)
	}
	for name, args := range map[string][]string{
		"hosting on all interfaces": {"--mode", "hosting"},
		"studio":                    {"--mode", "studio"},
	} {
		if _, err := Load(args, get(on)); err == nil {
			t.Errorf("%s must be refused", name)
		}
	}
	if cfg, err := Load([]string{"--mode", "hosting"}, get(map[string]string{"AUDIOBOOK_DEV_NO_AUTH": "false"})); err != nil || cfg.DevNoAuth {
		t.Fatalf("%+v %v", cfg, err)
	}
}

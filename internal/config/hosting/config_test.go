package hosting

import (
	"os"
	"path/filepath"
	"reflect"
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
		{"default", nil, nil, Config{Addr: "0.0.0.0:8080", DataDir: "./data", Storage: Storage{Kind: StorageFS}}},
		{"hosting flag", []string{"--mode", "hosting"}, nil, Config{Addr: "0.0.0.0:8080", DataDir: "./data", Storage: Storage{Kind: StorageFS}}},
		{"mode from env, case-insensitive", nil, map[string]string{"AUDIOBOOK_MODE": " Hosting "}, Config{Addr: "0.0.0.0:8080", DataDir: "./data", Storage: Storage{Kind: StorageFS}}},
		{"flag beats env", []string{"--mode", "hosting"}, map[string]string{"AUDIOBOOK_MODE": "studio"}, Config{Addr: "0.0.0.0:8080", DataDir: "./data", Storage: Storage{Kind: StorageFS}}},
		{"addr and data dir from env", nil, map[string]string{"AUDIOBOOK_ADDR": ":9000", "AUDIOBOOK_DATA_DIR": "/srv/books"}, Config{Addr: ":9000", DataDir: "/srv/books", Storage: Storage{Kind: StorageFS}}},
		{"addr and data dir flags", []string{"--addr", "127.0.0.1:1234", "--data-dir", "/tmp/x"}, map[string]string{"AUDIOBOOK_ADDR": "0.0.0.0:1", "AUDIOBOOK_DATA_DIR": "/nope"}, Config{Addr: "127.0.0.1:1234", DataDir: "/tmp/x", Storage: Storage{Kind: StorageFS}}},
		{"ignores studio publish url", nil, map[string]string{"AUDIOBOOK_PUBLISH_URL": "http://x.example.com", "AUDIOBOOK_PUBLISH_TOKEN": "t"}, Config{Addr: "0.0.0.0:8080", DataDir: "./data", PublishToken: "t", Storage: Storage{Kind: StorageFS}}},
		{"allows any addr without override", []string{"--addr", "0.0.0.0:80"}, nil, Config{Addr: "0.0.0.0:80", DataDir: "./data", Storage: Storage{Kind: StorageFS}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Load(tc.args, env(tc.env))
			if err != nil {
				t.Fatalf("Load() error = %v", err)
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
		{"studio flag refused", []string{"--mode", "studio"}, nil, RefusedStudioMode},
		{"studio env refused", nil, map[string]string{"AUDIOBOOK_MODE": "studio"}, RefusedStudioMode},
		{"stray argument", []string{"storag"}, nil, "unexpected argument"},
		{"unknown mode", []string{"--mode", "both"}, nil, "unknown mode"},
		{"bad flag", []string{"--nope"}, nil, "parse flags"},
		{"bad addr", []string{"--addr", "no-port"}, nil, "invalid listen address"},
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

func TestLoadStorage(t *testing.T) {
	if st, err := LoadStorage(env(nil)); err != nil || st.Kind != StorageFS {
		t.Fatalf("default = %+v %v", st, err)
	}
	full := map[string]string{
		"AUDIOBOOK_STORAGE": " S3 ", "AUDIOBOOK_S3_ENDPOINT": "ns.compat.objectstorage.eu-frankfurt-1.oraclecloud.com",
		"AUDIOBOOK_S3_REGION": "eu-frankfurt-1", "AUDIOBOOK_S3_BUCKET": "example-bucket",
		"AUDIOBOOK_S3_ACCESS_KEY": "AK", "AUDIOBOOK_S3_SECRET_KEY": "super-secret", "AUDIOBOOK_S3_REQUEST_WARN": "40000",
	}
	st, err := LoadStorage(env(full))
	if err != nil || st.Kind != StorageS3 || st.RequestWarn != 40000 || st.Bucket != "example-bucket" {
		t.Fatalf("%+v %v", st, err)
	}
	cfg, err := Load(nil, env(full))
	if err != nil || cfg.Storage.Kind != StorageS3 {
		t.Fatalf("%+v %v", cfg, err)
	}

	bad := func(mut func(m map[string]string)) error {
		m := map[string]string{}
		for k, v := range full {
			m[k] = v
		}
		mut(m)
		_, err := LoadStorage(env(m))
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

func TestDevNoAuthOnlyOnLoopback(t *testing.T) {
	on := map[string]string{"AUDIOBOOK_DEV_NO_AUTH": "true"}
	if cfg, err := Load([]string{"--addr", "127.0.0.1:8080"}, env(on)); err != nil || !cfg.DevNoAuth {
		t.Fatalf("%+v %v", cfg, err)
	}
	if _, err := Load(nil, env(on)); err == nil {
		t.Error("hosting on all interfaces must be refused")
	}
	if cfg, err := Load(nil, env(map[string]string{"AUDIOBOOK_DEV_NO_AUTH": "false"})); err != nil || cfg.DevNoAuth {
		t.Fatalf("%+v %v", cfg, err)
	}
}

func TestHostingIgnoresSettingsFile(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".audiobook")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(nil, env(map[string]string{"HOME": home})); err != nil {
		t.Fatal(err)
	}
}

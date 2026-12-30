package studio

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// testHome stands for the home folder, so that no test reaches the real one.
var testHome string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "config-studio-home-")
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
		{"default", nil, nil, Config{Addr: "127.0.0.1:9393", DataDir: DefaultDataDir(testHome)}},
		{"studio flag", []string{"--mode", "studio"}, nil, Config{Addr: "127.0.0.1:9393", DataDir: DefaultDataDir(testHome)}},
		{"mode from env, case-insensitive", nil, map[string]string{"AUDIOBOOK_MODE": " Studio "}, Config{Addr: "127.0.0.1:9393", DataDir: DefaultDataDir(testHome)}},
		{"flag beats env", []string{"--mode", "studio"}, map[string]string{"AUDIOBOOK_MODE": "hosting"}, Config{Addr: "127.0.0.1:9393", DataDir: DefaultDataDir(testHome)}},
		{"addr and data dir flags", []string{"--addr", "localhost:1234", "--data-dir", "/tmp/x"},
			map[string]string{"AUDIOBOOK_ADDR": "0.0.0.0:1", "AUDIOBOOK_DATA_DIR": "/nope"},
			Config{Addr: "localhost:1234", DataDir: "/tmp/x"}},
		{"ignores hosting storage", nil, map[string]string{"AUDIOBOOK_STORAGE": "bogus"},
			Config{Addr: "127.0.0.1:9393", DataDir: DefaultDataDir(testHome)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.want.SettingsFile = SettingsPath(testHome)
			tc.want.TTSURL = DefaultTTSURL
			tc.want.TTSAPI = "audiobook"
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
		{"hosting flag refused", []string{"--mode", "hosting"}, nil, RefusedHostingMode},
		{"hosting env refused", nil, map[string]string{"AUDIOBOOK_MODE": "hosting"}, RefusedHostingMode},
		{"stray argument", []string{"setpu"}, nil, "unexpected argument"},
		{"unknown mode", []string{"--mode", "both"}, nil, "unknown mode"},
		{"bad flag", []string{"--nope"}, nil, "parse flags"},
		{"bad addr", []string{"--addr", "no-port"}, nil, "invalid listen address"},
		{"all interfaces", []string{"--addr", "0.0.0.0:9393"}, nil, "loopback"},
		{"empty host", []string{"--addr", ":9393"}, nil, "loopback"},
		{"LAN ip", []string{"--addr", "192.168.1.5:9393"}, nil, "loopback"},
		{"unparsable host", []string{"--addr", "example.com:9393"}, nil, "loopback"},
		{"dev no auth refused", nil, map[string]string{"AUDIOBOOK_DEV_NO_AUTH": "true"}, "Hosting"},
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
		if _, err := Load([]string{"--addr", addr}, env(nil)); err != nil {
			t.Errorf("addr %q rejected: %v", addr, err)
		}
	}
}

func TestStudioInsecureLANOverride(t *testing.T) {
	got, err := Load([]string{"--addr", "0.0.0.0:9393"},
		env(map[string]string{"AUDIOBOOK_ALLOW_INSECURE_LAN": "TRUE"}))
	if err != nil || got.Addr != "0.0.0.0:9393" {
		t.Fatalf("override not honoured: %+v, %v", got, err)
	}
	if !got.AllowInsecureLAN {
		t.Fatal("the override is not kept for the request check")
	}
}

func TestTTSSettings(t *testing.T) {
	cfg, err := Load(nil, env(map[string]string{"AUDIOBOOK_TTS_TOKEN": "tok"}))
	if err != nil || cfg.TTSURL != "http://127.0.0.1:8000" || cfg.TTSToken != "tok" {
		t.Fatalf("%+v %v", cfg, err)
	}
	cfg, err = Load(nil, env(map[string]string{"AUDIOBOOK_TTS_URL": "https://tts.example.com/"}))
	if err != nil || cfg.TTSURL != "https://tts.example.com" {
		t.Fatalf("%+v %v", cfg, err)
	}
	for _, bad := range []string{"ftp://x", "not a url", "http://"} {
		if _, err := Load(nil, env(map[string]string{"AUDIOBOOK_TTS_URL": bad})); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

func TestPublishSettings(t *testing.T) {
	cfg, err := Load(nil, env(map[string]string{
		"AUDIOBOOK_PUBLISH_URL": "https://books.example.com/", "AUDIOBOOK_PUBLISH_TOKEN": "tok",
	}))
	if err != nil || cfg.PublishURL != "https://books.example.com" || cfg.PublishToken != "tok" {
		t.Fatalf("%+v %v", cfg, err)
	}
	for _, ok := range []string{"http://localhost:8080", "http://127.0.0.1:8080", "http://localhost"} {
		if _, err := Load(nil, env(map[string]string{"AUDIOBOOK_PUBLISH_URL": ok})); err != nil {
			t.Errorf("%s must be allowed: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://books.example.com", "ftp://x", "https://user:pw@books.example.com", "not a url", "https://"} {
		_, err := Load(nil, env(map[string]string{"AUDIOBOOK_PUBLISH_URL": bad}))
		if err == nil || strings.Contains(err.Error(), "pw@") {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
}

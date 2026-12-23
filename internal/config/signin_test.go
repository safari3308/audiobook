package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func signInHome(t *testing.T, content string) (string, func(map[string]string) func(string) string) {
	t.Helper()
	home := t.TempDir()
	if content != "" {
		if err := os.MkdirAll(filepath.Join(home, ".audiobook"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(SettingsPath(home), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home, func(env map[string]string) func(string) string {
		return func(k string) string {
			if k == "HOME" || k == "USERPROFILE" {
				return home
			}
			return env[k]
		}
	}
}

func TestSignInFromFileAndEnvironment(t *testing.T) {
	t.Chdir(t.TempDir())
	_, getenv := signInHome(t, `{"publicUrl":"https://bookstudio.example.com","oidcIssuer":"https://id.example.com",
		"oidcClientId":"file-id","oidcClientSecret":"file-secret","sessionKey":"file-key","oidcAdminEmails":"a@example.com"}`)
	cfg, err := Load(nil, getenv(map[string]string{EnvOIDCClientID: "env-id", EnvOIDCIssuer: "  ", "AUDIOBOOK_OIDC_ADMIN_ROLE": "boss"}))
	if err != nil {
		t.Fatal(err)
	}
	for env, want := range map[string]string{
		EnvPublicURL: "https://bookstudio.example.com", EnvOIDCIssuer: "https://id.example.com", EnvOIDCClientID: "env-id",
		EnvOIDCClientSecret: "file-secret", EnvSessionKey: "file-key", EnvAdminEmails: "a@example.com",
		"AUDIOBOOK_OIDC_ADMIN_ROLE": "boss", EnvOIDCOrgID: "",
	} {
		if got := cfg.SignInValue(env); got != want {
			t.Errorf("%s = %q, want %q", env, got, want)
		}
	}
	if !cfg.SignInOn() || !cfg.HasSettings {
		t.Error("sign-in is off")
	}
}

func TestEverySignInSettingAloneTurnsItOn(t *testing.T) {
	t.Chdir(t.TempDir())
	_, getenv := signInHome(t, "")
	cfg, err := Load(nil, getenv(nil))
	if err != nil || cfg.SignInOn() || cfg.SignIn != nil {
		t.Fatalf("%v %v", cfg.SignIn, err)
	}
	for _, s := range SignInSettings {
		cfg, err := Load(nil, getenv(map[string]string{s.Env: "x"}))
		if err != nil || cfg.SignInOn() != s.Alone {
			t.Errorf("%s: on = %v, %v", s.Env, cfg.SignInOn(), err)
		}
	}
	// Hosting reads none of this.
	cfg, err = Load([]string{"--mode", "hosting"}, getenv(map[string]string{EnvOIDCIssuer: "https://id.example.com"}))
	if err != nil || cfg.SignIn != nil {
		t.Fatalf("%v %v", cfg.SignIn, err)
	}
}

func TestSignInSettingsAreChecked(t *testing.T) {
	for name, values := range map[string]struct{ good, bad []string }{
		SettingPublicURL: {[]string{"https://a.example.com", "https://a.example.com:8443/"},
			[]string{"http://a.example.com", "a.example.com", "https://u:p@a.example.com", "https://a.example.com/x",
				"https://a.example.com?x=1", "https://a.example.com#", "https://bücher.example.com", "https://"}},
		SettingOIDCIssuer: {[]string{"https://id.example.com/realm", "http://127.0.0.1:9", "http://localhost:9"},
			[]string{"http://id.example.com", "id.example.com", "https://u@id.example.com", "https://id.example.com?a=1"}},
		SettingOIDCOrgID:        {[]string{"123", "a-b_c"}, []string{"a b", "x/y"}},
		SettingOIDCClientSecret: {[]string{"s3cret"}, []string{"a\nb"}},
	} {
		for _, v := range values.good {
			if err := CheckSetting(name, v); err != nil {
				t.Errorf("%s %q: %v", name, v, err)
			}
		}
		for _, v := range values.bad {
			err := CheckSetting(name, v)
			if err == nil {
				t.Errorf("%s %q passed", name, v)
			} else if strings.Contains(err.Error(), v) && len(v) > 3 && v != "https://" && v != "id.example.com" { // the examples
				t.Errorf("%s: the error quotes the value: %v", name, err)
			}
		}
	}
	if CheckSetting("nope", "x") == nil {
		t.Error("an unknown setting passed")
	}
	// A wrong value in the file stops the start, without being quoted.
	t.Chdir(t.TempDir())
	_, getenv := signInHome(t, `{"publicUrl":"http://secret.example.com"}`)
	if _, err := Load(nil, getenv(nil)); err == nil || !strings.Contains(err.Error(), "publicUrl") || strings.Contains(err.Error(), "secret.example") {
		t.Errorf("%v", err)
	}
}

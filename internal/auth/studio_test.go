package auth

import (
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/config"
)

func studioEnv() map[string]string {
	return map[string]string{
		"AUDIOBOOK_OIDC_ISSUER": "https://id.example.com", "AUDIOBOOK_OIDC_CLIENT_ID": "cid",
		"AUDIOBOOK_OIDC_CLIENT_SECRET": "cl1ent-s3cret", "AUDIOBOOK_PUBLIC_URL": "https://BookStudio.example.com:443/",
		"AUDIOBOOK_SESSION_KEY": goodKey,
	}
}

func TestLoadStudioConfig(t *testing.T) {
	c, err := LoadStudioConfig(env(studioEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if c.App != AppStudio || c.PublicURL != "https://bookstudio.example.com" || !c.SecureCookies() {
		t.Fatalf("%+v", c)
	}
	m := studioEnv()
	m["AUDIOBOOK_PUBLIC_URL"] = "https://studio.example.com:8443"
	if c, err = LoadStudioConfig(env(m)); err != nil || c.PublicURL != "https://studio.example.com:8443" {
		t.Fatalf("%v %v", c, err)
	}

	for _, name := range []string{"AUDIOBOOK_PUBLIC_URL", "AUDIOBOOK_OIDC_ISSUER", "AUDIOBOOK_OIDC_CLIENT_ID",
		"AUDIOBOOK_OIDC_CLIENT_SECRET", "AUDIOBOOK_SESSION_KEY"} {
		m := studioEnv()
		m[name] = "  "
		_, err := LoadStudioConfig(env(m))
		if err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "missing") {
			t.Errorf("without %s: %v", name, err)
		}
		if err != nil && (strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), goodKey)) {
			t.Errorf("without %s the error holds a secret", name)
		}
	}
	if _, err := LoadStudioConfig(env(nil)); err == nil {
		t.Error("nothing set is not a sign-in")
	}
	for name, bad := range map[string]string{
		"AUDIOBOOK_PUBLIC_URL": "http://localhost:9393", "AUDIOBOOK_OIDC_ISSUER": "http://id.example.com",
		"AUDIOBOOK_SESSION_KEY": "short", "AUDIOBOOK_OIDC_ORG_ID": "a b",
	} {
		m := studioEnv()
		m[name] = bad
		if _, err := LoadStudioConfig(env(m)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(studioRequired) != 5 || settingName(config.EnvSessionKey) != "sessionKey" || settingName("X") != "" {
		t.Error("required settings")
	}
}

func TestCookieNames(t *testing.T) {
	for _, tc := range []struct {
		c                       Config
		session, login, sPurpos string
	}{
		{Config{PublicURL: "https://a.example.com"}, "ab_session", "ab_login", "session"},
		{Config{PublicURL: "https://a.example.com", App: AppStudio}, "__Host-ab_studio", "__Host-ab_studio_login", "studio-session"},
		{Config{PublicURL: "http://localhost", App: AppStudio}, "ab_studio", "ab_studio_login", "studio-session"},
	} {
		session, login, _ := tc.c.cookies()
		purpose, _ := tc.c.purposes()
		if session != tc.session || login != tc.login || purpose != tc.sPurpos {
			t.Errorf("%+v: %s %s %s", tc.c, session, login, purpose)
		}
	}
}

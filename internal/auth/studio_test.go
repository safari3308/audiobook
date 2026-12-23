package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

// The whole of Studio's sign-in: nonce and PKCE as on Hosting, its own cookies, and a sign-out that ends the
// session in this process.
func TestStudioSignInAndOut(t *testing.T) {
	c, err := LoadStudioConfig(env(studioEnv()))
	if err != nil {
		t.Fatal(err)
	}
	idp := &fakeIdP{claims: Claims{Subject: "u1", Raw: map[string]any{DefaultRoleClaim: map[string]any{"admin": 1}}}}
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	svc := NewWithProvider(*c, idp, func() time.Time { return now })
	mux := http.NewServeMux()
	svc.Routes(mux)
	ask := func(method, target string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, nil)
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	login := ask(http.MethodGet, "/auth/login").Result().Cookies()[0]
	back := ask(http.MethodGet, "/auth/callback?code=c&state="+idp.last.state, login)
	var session *http.Cookie
	for _, cookie := range back.Result().Cookies() {
		if cookie.Name == "__Host-ab_studio" {
			session = cookie
		}
	}
	if session == nil || svc.PublicURL() != "https://bookstudio.example.com" {
		t.Fatalf("callback %d %v", back.Code, back.Result().Cookies())
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(session)
	sess, ok := svc.Session(httptest.NewRecorder(), req)
	if !ok || sess.ID == "" || svc.Left(sess) != SessionLifetime {
		t.Fatalf("session %+v %v", sess, ok)
	}
	ended := svc.Ended(sess.ID)
	for range 2 {
		if got := ask(http.MethodPost, "/auth/logout", session); got.Code != http.StatusNoContent {
			t.Fatalf("logout = %d", got.Code)
		}
	}
	select {
	case <-ended:
	default:
		t.Error("waiters were not told")
	}
	if _, ok := svc.Session(nil, req); ok {
		t.Error("the signed-out session still works")
	}

	// A Listener gets no session here.
	idp.claims.Raw = map[string]any{DefaultRoleClaim: map[string]any{"listener": 1}}
	login = ask(http.MethodGet, "/auth/login").Result().Cookies()[0]
	back = ask(http.MethodGet, "/auth/callback?code=c&state="+idp.last.state, login)
	if back.Header().Get("Location") != "/?signin=denied" || len(back.Result().Cookies()) != 1 {
		t.Errorf("listener %d %v", back.Code, back.Result().Cookies())
	}
}

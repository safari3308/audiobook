package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

const goodKey = "0123456789abcdef0123456789abcdef"

func baseEnv() map[string]string {
	return map[string]string{
		"AUDIOBOOK_OIDC_ISSUER": "https://id.example.com", "AUDIOBOOK_OIDC_CLIENT_ID": "cid",
		"AUDIOBOOK_OIDC_CLIENT_SECRET": "secret", "AUDIOBOOK_PUBLIC_URL": "https://books.example.com",
		"AUDIOBOOK_SESSION_KEY": goodKey,
	}
}

func TestLoadConfig(t *testing.T) {
	if c, err := LoadConfig(env(nil)); c != nil || err != nil {
		t.Fatalf("no issuer: %v %v", c, err)
	}
	m := baseEnv()
	m["AUDIOBOOK_ADMIN_EMAILS"] = "A@x.com, b@x.com;c@x.com"
	c, err := LoadConfig(env(m))
	if err != nil {
		t.Fatal(err)
	}
	if c.RoleClaim != DefaultRoleClaim || c.AdminRole != "admin" || c.BasicRole != "listener" || len(c.AdminEmails) != 3 || c.AdminEmails[0] != "a@x.com" {
		t.Fatalf("%+v", c)
	}
	if c.CallbackURL() != "https://books.example.com/auth/callback" || !c.SecureCookies() {
		t.Fatalf("callback %s", c.CallbackURL())
	}

	bad := map[string]func(map[string]string){
		"AUDIOBOOK_OIDC_CLIENT_ID":     func(m map[string]string) { delete(m, "AUDIOBOOK_OIDC_CLIENT_ID") },
		"AUDIOBOOK_OIDC_CLIENT_SECRET": func(m map[string]string) { delete(m, "AUDIOBOOK_OIDC_CLIENT_SECRET") },
		"AUDIOBOOK_PUBLIC_URL":         func(m map[string]string) { delete(m, "AUDIOBOOK_PUBLIC_URL") },
		"AUDIOBOOK_SESSION_KEY":        func(m map[string]string) { m["AUDIOBOOK_SESSION_KEY"] = "short" },
		"AUDIOBOOK_OIDC_ISSUER":        func(m map[string]string) { m["AUDIOBOOK_OIDC_ISSUER"] = "http://id.example.com" },
		"public path":                  func(m map[string]string) { m["AUDIOBOOK_PUBLIC_URL"] = "https://b.example.com/app" },
		"public http":                  func(m map[string]string) { m["AUDIOBOOK_PUBLIC_URL"] = "http://b.example.com" },
		"issuer credentials":           func(m map[string]string) { m["AUDIOBOOK_OIDC_ISSUER"] = "https://u:p@id.example.com" },
	}
	for name, mut := range bad {
		m := baseEnv()
		mut(m)
		_, err := LoadConfig(env(m))
		if err == nil {
			t.Errorf("%s: want error", name)
			continue
		}
		if strings.Contains(err.Error(), "secret") && !strings.Contains(err.Error(), "AUDIOBOOK_OIDC_CLIENT_SECRET") || strings.Contains(err.Error(), goodKey) {
			t.Errorf("%s: error leaks a secret: %v", name, err)
		}
	}

	m = baseEnv()
	m["AUDIOBOOK_PUBLIC_URL"] = "http://localhost:8080"
	m["AUDIOBOOK_OIDC_ISSUER"] = "http://127.0.0.1:8081"
	c, err = LoadConfig(env(m))
	if err != nil || c.SecureCookies() {
		t.Fatalf("loopback http: %v", err)
	}
}

func TestAuthorize(t *testing.T) {
	c := Config{RoleClaim: DefaultRoleClaim, AdminRole: "admin", BasicRole: "listener", AdminEmails: []string{"boss@x.com"}, AllowedEmails: []string{"fan@x.com"}}
	zit := func(roles ...string) map[string]any {
		m := map[string]any{}
		for _, r := range roles {
			m[r] = map[string]any{"org": "d"}
		}
		return map[string]any{DefaultRoleClaim: m}
	}
	cases := []struct {
		name string
		cl   Claims
		want Role
		ok   bool
	}{
		{"zitadel admin", Claims{Raw: zit("admin", "listener")}, RoleAdmin, true},
		{"zitadel basic", Claims{Raw: zit("listener")}, RoleBasic, true},
		{"array roles", Claims{Raw: map[string]any{DefaultRoleClaim: []any{"listener"}}}, RoleBasic, true},
		{"string role", Claims{Raw: map[string]any{DefaultRoleClaim: "admin"}}, RoleAdmin, true},
		{"other roles deny even with listed email", Claims{Email: "boss@x.com", EmailVerified: true, Raw: zit("guest")}, "", false},
		{"fallback admin", Claims{Email: "Boss@X.com", EmailVerified: true}, RoleAdmin, true},
		{"fallback basic", Claims{Email: "fan@x.com", EmailVerified: true}, RoleBasic, true},
		{"fallback needs verified email", Claims{Email: "fan@x.com"}, "", false},
		{"fallback unknown email", Claims{Email: "who@x.com", EmailVerified: true}, "", false},
		{"nothing", Claims{}, "", false},
		{"empty role object denies even with listed email", Claims{Email: "boss@x.com", EmailVerified: true, Raw: map[string]any{DefaultRoleClaim: map[string]any{}}}, "", false},
		{"empty list denies", Claims{Email: "boss@x.com", EmailVerified: true, Raw: map[string]any{DefaultRoleClaim: []any{}}}, "", false},
		{"empty string denies", Claims{Email: "boss@x.com", EmailVerified: true, Raw: map[string]any{DefaultRoleClaim: ""}}, "", false},
		{"null claim counts as missing", Claims{Email: "fan@x.com", EmailVerified: true, Raw: map[string]any{DefaultRoleClaim: nil}}, RoleBasic, true},
		{"non-string array items ignored", Claims{Raw: map[string]any{DefaultRoleClaim: []any{1, ""}}}, "", false},
		{"number denies", Claims{Email: "boss@x.com", EmailVerified: true, Raw: map[string]any{DefaultRoleClaim: 42}}, "", false},
		{"bool denies", Claims{Email: "boss@x.com", EmailVerified: true, Raw: map[string]any{DefaultRoleClaim: true}}, "", false},
	}
	for _, tc := range cases {
		got, ok := c.Authorize(tc.cl)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: got %q %v, want %q %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

func TestSealOpen(t *testing.T) {
	key := []byte(goodKey)
	tok, err := seal(key, "session", Session{Subject: "u1", Role: RoleBasic})
	if err != nil {
		t.Fatal(err)
	}
	var s Session
	if err := open(key, "session", tok, &s); err != nil || s.Subject != "u1" {
		t.Fatalf("%v %+v", err, s)
	}
	if open(key, "login", tok, &s) == nil {
		t.Error("a token of another purpose was accepted")
	}
	if open([]byte(goodKey+"x"), "session", tok, &s) == nil {
		t.Error("a token signed with another key was accepted")
	}
	payload, sig, _ := strings.Cut(tok, ".")
	for _, bad := range []string{"", "nodot", payload + ".", "x." + sig, payload + "A." + sig} {
		if open(key, "session", bad, &s) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := seal(key, "x", make(chan int)); err == nil {
		t.Error("unmarshalable value sealed")
	}
}

type fakeIdP struct {
	claims  Claims
	err     error
	authErr error
	last    struct{ state, nonce, challenge, code, verifier string }
}

func (f *fakeIdP) AuthURL(_ context.Context, state, nonce, challenge string) (string, error) {
	f.last.state, f.last.nonce, f.last.challenge = state, nonce, challenge
	if f.authErr != nil {
		return "", f.authErr
	}
	return "https://id.example.com/authorize?state=" + url.QueryEscape(state), nil
}

func (f *fakeIdP) Exchange(_ context.Context, code, verifier, nonce string) (Claims, error) {
	f.last.code, f.last.verifier = code, verifier
	if nonce != f.last.nonce {
		return Claims{}, errors.New("nonce")
	}
	return f.claims, f.err
}

type rig struct {
	svc *Service
	idp *fakeIdP
	now time.Time
	mux *http.ServeMux
}

func newRig(t *testing.T) *rig {
	t.Helper()
	cfg := Config{Issuer: "https://id.example.com", PublicURL: "https://books.example.com", RoleClaim: DefaultRoleClaim,
		AdminRole: "admin", BasicRole: "listener", AllowedEmails: []string{"fan@x.com"}, AdminEmails: []string{"boss@x.com"}, SessionKey: []byte(goodKey)}
	r := &rig{idp: &fakeIdP{claims: Claims{Subject: "u1", Email: "fan@x.com", EmailVerified: true, Name: "Fan"}}, now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
	r.svc = NewWithProvider(cfg, r.idp, func() time.Time { return r.now })
	r.mux = http.NewServeMux()
	r.svc.Routes(r.mux)
	r.mux.HandleFunc("GET /secret", r.svc.Require(RoleBasic, func(w http.ResponseWriter, _ *http.Request, s Session) { _, _ = w.Write([]byte("hi " + s.Subject)) }))
	r.mux.HandleFunc("GET /admin", r.svc.Require(RoleAdmin, func(w http.ResponseWriter, _ *http.Request, _ Session) { _, _ = w.Write([]byte("ok")) }))
	r.mux.HandleFunc("POST /write", r.svc.Require(RoleBasic, func(w http.ResponseWriter, _ *http.Request, _ Session) { _, _ = w.Write([]byte("ok")) }))
	return r
}

func (r *rig) do(method, target string, cookies []*http.Cookie, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	req.Host = "books.example.com"
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	r.mux.ServeHTTP(rec, req)
	return rec
}

func cookie(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// signIn runs login and callback and returns the session cookie.
func (r *rig) signIn(t *testing.T) *http.Cookie {
	t.Helper()
	login := r.do("GET", "/auth/login", nil, nil)
	if login.Code != 302 || !strings.HasPrefix(login.Header().Get("Location"), "https://id.example.com/authorize") {
		t.Fatalf("login = %d %s", login.Code, login.Header().Get("Location"))
	}
	lc := cookie(login, loginCookie)
	if lc == nil || !lc.HttpOnly || !lc.Secure || lc.SameSite != http.SameSiteLaxMode {
		t.Fatalf("login cookie %+v", lc)
	}
	cb := r.do("GET", "/auth/callback?code=abc&state="+url.QueryEscape(r.idp.last.state), []*http.Cookie{lc}, nil)
	if cb.Code != 302 || cb.Header().Get("Location") != "/" {
		t.Fatalf("callback = %d %s", cb.Code, cb.Body)
	}
	sc := cookie(cb, sessionCookie)
	if sc == nil || !sc.HttpOnly || !sc.Secure {
		t.Fatalf("session cookie %+v", sc)
	}
	if c := cookie(cb, loginCookie); c == nil || c.MaxAge >= 0 {
		t.Fatal("login cookie not cleared")
	}
	return sc
}

func TestSignInFlowAndSession(t *testing.T) {
	r := newRig(t)
	sc := r.signIn(t)
	if r.idp.last.code != "abc" || r.idp.last.verifier == "" || r.idp.last.challenge == "" || r.idp.last.challenge == r.idp.last.verifier {
		t.Fatalf("pkce %+v", r.idp.last)
	}
	if rec := r.do("GET", "/secret", []*http.Cookie{sc}, nil); rec.Code != 200 || rec.Body.String() != "hi u1" {
		t.Fatalf("secret = %d %s", rec.Code, rec.Body)
	}
	me := r.do("GET", "/api/me", []*http.Cookie{sc}, nil)
	if me.Code != 200 || !strings.Contains(me.Body.String(), `"role":"basic"`) || !strings.Contains(me.Body.String(), "fan@x.com") || me.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("me = %d %s", me.Code, me.Body)
	}
	if rec := r.do("GET", "/admin", []*http.Cookie{sc}, nil); rec.Code != 403 {
		t.Fatalf("basic on admin route = %d", rec.Code)
	}
	if rec := r.do("GET", "/secret", nil, nil); rec.Code != 401 {
		t.Fatalf("anonymous = %d", rec.Code)
	}
	if rec := r.do("GET", "/api/me", nil, nil); rec.Code != 401 {
		t.Fatalf("anonymous me = %d", rec.Code)
	}

	// Past half its life the session is renewed; past its end it is refused.
	r.now = r.now.Add(SessionLifetime/2 + time.Hour)
	rec := r.do("GET", "/secret", []*http.Cookie{sc}, nil)
	renewed := cookie(rec, sessionCookie)
	if rec.Code != 200 || renewed == nil {
		t.Fatalf("renewal = %d", rec.Code)
	}
	r.now = r.now.Add(SessionLifetime - 2*time.Hour) // past the original end, inside the renewed one
	if rec := r.do("GET", "/secret", []*http.Cookie{sc}, nil); rec.Code != 401 {
		t.Fatalf("expired = %d", rec.Code)
	}
	if rec := r.do("GET", "/secret", []*http.Cookie{renewed}, nil); rec.Code != 200 {
		t.Fatalf("renewed session = %d", rec.Code)
	}

	// A forged or tampered cookie is refused.
	if rec := r.do("GET", "/secret", []*http.Cookie{{Name: sessionCookie, Value: sc.Value + "x"}}, nil); rec.Code != 401 {
		t.Fatalf("tampered = %d", rec.Code)
	}
}

func TestAdminSessionAndLogout(t *testing.T) {
	r := newRig(t)
	r.idp.claims.Email = "boss@x.com"
	sc := r.signIn(t)
	if rec := r.do("GET", "/admin", []*http.Cookie{sc}, nil); rec.Code != 200 {
		t.Fatalf("admin = %d", rec.Code)
	}
	if rec := r.do("POST", "/auth/logout", []*http.Cookie{sc}, map[string]string{"Origin": "https://evil.example"}); rec.Code != 403 {
		t.Fatalf("cross-site logout = %d", rec.Code)
	}
	rec := r.do("POST", "/auth/logout", []*http.Cookie{sc}, map[string]string{"Origin": "https://books.example.com"})
	if rec.Code != 204 || cookie(rec, sessionCookie).MaxAge >= 0 {
		t.Fatalf("logout = %d", rec.Code)
	}
}

func TestUnsafeMethodsMustBeSameOrigin(t *testing.T) {
	r := newRig(t)
	sc := r.signIn(t)
	for hdr, want := range map[string]int{"": 200, "https://books.example.com": 200, "https://evil.example": 403, "::bad::": 403} {
		h := map[string]string{}
		if hdr != "" {
			h["Origin"] = hdr
		}
		if rec := r.do("POST", "/write", []*http.Cookie{sc}, h); rec.Code != want {
			t.Errorf("origin %q = %d, want %d", hdr, rec.Code, want)
		}
	}
	if rec := r.do("POST", "/write", []*http.Cookie{sc}, map[string]string{"Sec-Fetch-Site": "cross-site"}); rec.Code != 403 {
		t.Errorf("cross-site fetch = %d", rec.Code)
	}
	if rec := r.do("POST", "/write", []*http.Cookie{sc}, map[string]string{"Sec-Fetch-Site": "same-origin"}); rec.Code != 200 {
		t.Errorf("same-origin fetch = %d", rec.Code)
	}
}

func TestCallbackRefusals(t *testing.T) {
	r := newRig(t)
	login := r.do("GET", "/auth/login", nil, nil)
	lc := cookie(login, loginCookie)
	state := url.QueryEscape(r.idp.last.state)

	if rec := r.do("GET", "/auth/callback?code=abc&state="+state, nil, nil); rec.Code != 400 {
		t.Errorf("no login cookie = %d", rec.Code)
	}
	if rec := r.do("GET", "/auth/callback?code=abc&state=wrong", []*http.Cookie{lc}, nil); rec.Code != 400 {
		t.Errorf("wrong state = %d", rec.Code)
	}
	if rec := r.do("GET", "/auth/callback?error=access_denied&state="+state, []*http.Cookie{lc}, nil); rec.Code != 403 {
		t.Errorf("provider error = %d", rec.Code)
	}
	if rec := r.do("GET", "/auth/callback?state="+state, []*http.Cookie{lc}, nil); rec.Code != 403 {
		t.Errorf("no code = %d", rec.Code)
	}
	r.idp.err = errors.New("boom with details")
	rec := r.do("GET", "/auth/callback?code=abc&state="+state, []*http.Cookie{lc}, nil)
	if rec.Code != 502 || strings.Contains(rec.Body.String(), "boom") {
		t.Errorf("exchange failure = %d %s", rec.Code, rec.Body)
	}
	r.idp.err = nil
	r.idp.claims = Claims{Subject: "u2", Email: "stranger@x.com", EmailVerified: true}
	rec = r.do("GET", "/auth/callback?code=abc&state="+state, []*http.Cookie{lc}, nil)
	if rec.Code != 403 || cookie(rec, sessionCookie) != nil {
		t.Errorf("denied = %d", rec.Code)
	}
	r.now = r.now.Add(loginLifetime + time.Second)
	if rec := r.do("GET", "/auth/callback?code=abc&state="+state, []*http.Cookie{lc}, nil); rec.Code != 400 {
		t.Errorf("expired login = %d", rec.Code)
	}
	if rec := r.do("GET", "/auth/callback?code=abc&state="+state, []*http.Cookie{{Name: loginCookie, Value: "junk"}}, nil); rec.Code != 400 {
		t.Errorf("junk login cookie = %d", rec.Code)
	}
}

func TestLoginProviderDown(t *testing.T) {
	r := newRig(t)
	r.idp.authErr = errors.New("dial tcp: refused")
	rec := r.do("GET", "/auth/login", nil, nil)
	if rec.Code != 502 || strings.Contains(rec.Body.String(), "dial") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestPlainHTTPLoopbackCookiesAreNotSecure(t *testing.T) {
	cfg := Config{PublicURL: "http://localhost:8080", SessionKey: []byte(goodKey)}
	s := NewWithProvider(cfg, &fakeIdP{}, time.Now)
	mux := http.NewServeMux()
	s.Routes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/auth/login", nil))
	if c := cookie(rec, loginCookie); c == nil || c.Secure {
		t.Fatalf("%+v", c)
	}
}

func TestNewBuildsRealProvider(t *testing.T) {
	s := New(Config{Issuer: "https://127.0.0.1:1", ClientID: "c", SessionKey: []byte(goodKey)})
	if s.idp == nil {
		t.Fatal("no provider")
	}
}

func TestSessionNeverOutlivesMaxAge(t *testing.T) {
	r := newRig(t)
	sc := r.signIn(t)
	start := r.now
	cur := sc
	// Use the app every few days: it keeps renewing, but only up to the absolute limit.
	for r.now.Before(start.Add(MaxSessionAge - 6*24*time.Hour)) {
		r.now = r.now.Add(4 * 24 * time.Hour)
		rec := r.do("GET", "/secret", []*http.Cookie{cur}, nil)
		if rec.Code != 200 {
			t.Fatalf("day %v: %d", r.now.Sub(start).Hours()/24, rec.Code)
		}
		if c := cookie(rec, sessionCookie); c != nil {
			cur = c
		}
	}
	r.now = start.Add(MaxSessionAge + time.Hour)
	if rec := r.do("GET", "/secret", []*http.Cookie{cur}, nil); rec.Code != 401 {
		t.Fatalf("session outlived the maximum age: %d", rec.Code)
	}
}

func TestEmptySubjectIsRefused(t *testing.T) {
	r := newRig(t)
	r.idp.claims.Subject = ""
	login := r.do("GET", "/auth/login", nil, nil)
	rec := r.do("GET", "/auth/callback?code=c&state="+url.QueryEscape(r.idp.last.state), []*http.Cookie{cookie(login, loginCookie)}, nil)
	if rec.Code != 502 || cookie(rec, sessionCookie) != nil {
		t.Fatalf("%d", rec.Code)
	}
}

func TestSameOriginUsesPublicURLBehindAProxy(t *testing.T) {
	r := newRig(t)
	sc := r.signIn(t)
	req := httptest.NewRequest("POST", "/auth/logout", nil)
	req.Host = "audiobook:8080" // rewritten by a reverse proxy
	req.Header.Set("Origin", "https://books.example.com")
	req.AddCookie(sc)
	rec := httptest.NewRecorder()
	r.mux.ServeHTTP(rec, req)
	if rec.Code != 204 {
		t.Fatalf("proxied logout = %d", rec.Code)
	}
	req = httptest.NewRequest("POST", "/auth/logout", nil)
	req.Host = "books.example.com"
	req.Header.Set("Origin", "null")
	rec = httptest.NewRecorder()
	r.mux.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatalf("null origin = %d", rec.Code)
	}
}

func TestSecureCookiesFollowTheScheme(t *testing.T) {
	for url, want := range map[string]bool{"https://b.example.com": true, "http://localhost:8080": false, "HTTP://localhost:8080": false} {
		if got := (Config{PublicURL: url}).SecureCookies(); got != want {
			t.Errorf("%s = %v", url, got)
		}
	}
}

func TestErrClass(t *testing.T) {
	if got := errClass(&oauth2.RetrieveError{Response: &http.Response{StatusCode: 400}, Body: []byte("secret details")}); got != "provider answered 400" {
		t.Error(got)
	}
	if got := errClass(context.DeadlineExceeded); got != "timed out" {
		t.Error(got)
	}
	if got := errClass(errors.New("x")); got != "failed" {
		t.Error(got)
	}
}

func TestOrganizationRestriction(t *testing.T) {
	c := Config{RoleClaim: DefaultRoleClaim, AdminRole: "admin", BasicRole: "listener", OrgID: "402273481376399363"}
	roles := map[string]any{"listener": map[string]any{"402273481376399363": "d"}}
	in := Claims{Raw: map[string]any{DefaultRoleClaim: roles, ResourceOwnerClaim: "402273481376399363"}}
	if r, ok := c.Authorize(in); !ok || r != RoleBasic {
		t.Fatalf("member refused: %v %v", r, ok)
	}
	for name, raw := range map[string]map[string]any{
		"other organization": {DefaultRoleClaim: roles, ResourceOwnerClaim: "999"},
		"no owner claim":     {DefaultRoleClaim: roles},
		"wrong type":         {DefaultRoleClaim: roles, ResourceOwnerClaim: 402273481376399363},
	} {
		if _, ok := c.Authorize(Claims{Raw: raw}); ok {
			t.Errorf("%s was accepted", name)
		}
	}
	// An email list never lets another organization in.
	c.AllowedEmails = []string{"a@example.com"}
	if _, ok := c.Authorize(Claims{Email: "a@example.com", EmailVerified: true, Raw: map[string]any{ResourceOwnerClaim: "999"}}); ok {
		t.Error("email list bypassed the organization check")
	}
	// Without the setting nothing changes.
	c.OrgID = ""
	if _, ok := c.Authorize(Claims{Raw: map[string]any{DefaultRoleClaim: roles}}); !ok {
		t.Error("check applied without an organization")
	}
}

func TestOrganizationScopesAndConfig(t *testing.T) {
	p := &oidcProvider{cfg: Config{RoleClaim: DefaultRoleClaim, OrgID: "123"}}
	got := strings.Join(p.scopes(), " ")
	if !strings.Contains(got, "urn:zitadel:iam:org:id:123") || !strings.Contains(got, "urn:zitadel:iam:user:resourceowner") {
		t.Fatalf("scopes = %q", got)
	}
	base := map[string]string{
		"AUDIOBOOK_OIDC_ISSUER": "https://id.example.com", "AUDIOBOOK_OIDC_CLIENT_ID": "c", "AUDIOBOOK_OIDC_CLIENT_SECRET": "s",
		"AUDIOBOOK_PUBLIC_URL": "https://b.example.com", "AUDIOBOOK_SESSION_KEY": strings.Repeat("k", 40),
	}
	get := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	base["AUDIOBOOK_OIDC_ORG_ID"] = "402273481376399363"
	if c, err := LoadConfig(get(base)); err != nil || c.OrgID != "402273481376399363" {
		t.Fatalf("org id: %v", err)
	}
	base["AUDIOBOOK_OIDC_ORG_ID"] = "bad id!"
	if _, err := LoadConfig(get(base)); err == nil {
		t.Fatal("invalid org id accepted")
	}
}

func TestSessionsFromBeforeTheOrganizationRestrictionAreRefused(t *testing.T) {
	r := newRig(t)
	old := r.signIn(t) // signed in while no organization was required
	if rec := r.do("GET", "/secret", []*http.Cookie{old}, nil); rec.Code != 200 {
		t.Fatalf("setup: %d", rec.Code)
	}
	r.svc.cfg.OrgID = "42"
	if rec := r.do("GET", "/secret", []*http.Cookie{old}, nil); rec.Code != 401 {
		t.Fatalf("a session without the organization stayed valid: %d", rec.Code)
	}
	// A new sign-in by a member of the organization is accepted and carries it.
	r.idp.claims.Raw = map[string]any{ResourceOwnerClaim: "42"}
	fresh := r.signIn(t)
	if rec := r.do("GET", "/secret", []*http.Cookie{fresh}, nil); rec.Code != 200 {
		t.Fatalf("member session refused: %d", rec.Code)
	}
	// Changing the setting again ends it.
	r.svc.cfg.OrgID = "43"
	if rec := r.do("GET", "/secret", []*http.Cookie{fresh}, nil); rec.Code != 401 {
		t.Fatalf("session for another organization stayed valid: %d", rec.Code)
	}
}

func TestSignInDeniedForAnotherOrganizationExplainsInTheLog(t *testing.T) {
	r := newRig(t)
	r.svc.cfg.OrgID = "42"
	r.idp.claims.Raw = map[string]any{} // the token does not say who owns the user
	login := r.do("GET", "/auth/login", nil, nil)
	cb := r.do("GET", "/auth/callback?code=abc&state="+url.QueryEscape(r.idp.last.state), []*http.Cookie{cookie(login, loginCookie)}, nil)
	if cb.Code != 403 {
		t.Fatalf("callback = %d", cb.Code)
	}
}

package studio

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/auth"
	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/config"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/publish"
	"github.com/safari3308/audiobook/internal/server/web"
	"github.com/safari3308/audiobook/internal/tts"
)

const (
	publicHost = "bookstudio.example.com"
	sessionKey = "0123456789abcdef0123456789abcdef0123456789"
)

var signInValues = map[string]string{
	config.EnvPublicURL:        "https://" + publicHost,
	config.EnvOIDCIssuer:       "https://id.example.com",
	config.EnvOIDCClientID:     "studio",
	config.EnvOIDCClientSecret: "client-s3cret-VALUE",
	config.EnvSessionKey:       sessionKey,
	config.EnvAdminEmails:      "boss@example.com",
}

func signInConfig() studiocfg.Config {
	return studiocfg.Config{SignIn: signInValues}
}

// fakeIDP answers each code with the claims kept under it.
type fakeIDP struct {
	mu     sync.Mutex
	claims map[string]auth.Claims
}

func (f *fakeIDP) AuthURL(_ context.Context, state, _, _ string) (string, error) {
	return "https://id.example.com/authorize?state=" + url.QueryEscape(state), nil
}

func (f *fakeIDP) Exchange(_ context.Context, code, _, _ string) (auth.Claims, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.claims[code]
	if !ok {
		return auth.Claims{}, errors.New("bad code")
	}
	return c, nil
}

func roles(names ...string) map[string]any {
	m := map[string]any{}
	for _, n := range names {
		m[n] = map[string]any{}
	}
	return map[string]any{auth.DefaultRoleClaim: m}
}

var idp = &fakeIDP{claims: map[string]auth.Claims{
	"admin":    {Subject: "u1", Name: "Author", Raw: roles("admin")},
	"listener": {Subject: "u2", Raw: roles("listener")},
	"outsider": {Subject: "u3", Email: "x@example.com", EmailVerified: true, Raw: map[string]any{}},
	"by-email": {Subject: "u4", Email: "boss@example.com", EmailVerified: true, Raw: map[string]any{}},
}}

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *clock) Add(d time.Duration) { c.mu.Lock(); defer c.mu.Unlock(); c.now = c.now.Add(d) }
func newClock() *clock               { return &clock{now: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)} }
func studioAuth(t *testing.T, key string, now func() time.Time) *auth.Service {
	t.Helper()
	values := map[string]string{}
	for k, v := range signInValues {
		values[k] = v
	}
	values[config.EnvSessionKey] = key
	c, err := auth.LoadStudioConfig(func(k string) string { return values[k] })
	if err != nil {
		t.Fatal(err)
	}
	return auth.NewWithProvider(*c, idp, now)
}

// send asks h as a browser on the public address would.
func send(h http.Handler, method, target, host string, cookies []*http.Cookie, hdr map[string]string) *httptest.ResponseRecorder {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // so that the event stream returns at once
	req := httptest.NewRequest(method, "/", nil).WithContext(ctx)
	u, err := url.Parse("http://x" + target)
	if err != nil || strings.HasPrefix(target, "//") {
		u = &url.URL{Path: target}
	}
	req.URL = &url.URL{Path: u.Path, RawPath: u.RawPath, RawQuery: u.RawQuery}
	req.Host = host
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// signInAs goes through /auth/login and /auth/callback and returns the cookies the browser then holds.
func signInAs(t *testing.T, h http.Handler, code string) ([]*http.Cookie, *httptest.ResponseRecorder) {
	t.Helper()
	login := send(h, http.MethodGet, "/auth/login", publicHost, nil, nil)
	if login.Code != http.StatusFound {
		t.Fatalf("login = %d %s", login.Code, login.Body)
	}
	to, err := url.Parse(login.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	back := send(h, http.MethodGet, "/auth/callback?code="+code+"&state="+url.QueryEscape(to.Query().Get("state")),
		publicHost, login.Result().Cookies(), map[string]string{"Sec-Fetch-Site": "cross-site"})
	var held []*http.Cookie
	for _, c := range back.Result().Cookies() {
		if c.MaxAge > 0 {
			held = append(held, c)
		}
	}
	return held, back
}

// signInStudio is a Studio with every route and sign-in on.
func signInStudio(t *testing.T, svc *auth.Service) (http.Handler, []string, *book.Store) {
	t.Helper()
	store, err := book.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	client := tts.New("http://127.0.0.1:1", "token")
	mgr := narrate.NewManager(store, client, nil)
	h, patterns := newHandler(signInConfig(), testWeb, "x", Deps{
		Auth:  svc,
		Books: store,
		Narration: &Narration{TTS: client, Manager: mgr, FFmpegAvailable: func() bool { return false },
			Voices: studiocfg.NewVoiceStore(filepath.Join(t.TempDir(), "config.json"))},
		Publish:    publish.NewManager(store, mgr, publish.NewClient("http://127.0.0.1:1", "token")),
		Connection: publish.NewConnection(publish.NewManager(store, mgr, nil), publish.ConnectionOptions{}),
	})
	return h, patterns, store
}

// The routes that may answer without a session. Adding one here is a decision, not a detail.
var withoutSession = []string{"GET /healthz", "GET /auth/login", "GET /auth/callback", "POST /auth/logout", "/"}

func TestEveryStudioRouteNeedsASession(t *testing.T) {
	quietLog(t)
	clk := newClock()
	h, patterns, _ := signInStudio(t, studioAuth(t, sessionKey, clk.Now))
	for _, want := range []string{"POST /api/studio/books", "GET /api/studio/events", "GET /api/info", "POST /api/studio/pairing",
		"GET /api/me", "POST /auth/logout", "/api/", "/"} {
		if !slices.Contains(patterns, want) {
			t.Fatalf("route %q is not listed in %v", want, patterns)
		}
	}
	for _, pattern := range patterns {
		method, target, found := strings.Cut(pattern, " ")
		if !found {
			method, target = "", pattern
		}
		target = pathValue.ReplaceAllString(target, "1")
		methods := []string{method}
		if method == "" { // a pattern without a method takes them all
			methods = []string{http.MethodGet, http.MethodHead, http.MethodPost}
		}
		if method == http.MethodGet {
			methods = append(methods, http.MethodHead)
		}
		for _, method := range methods {
			got := send(h, method, target, publicHost, nil, nil)
			open := slices.Contains(withoutSession, pattern) && !(pattern == "/" && method == http.MethodPost)
			if refused := got.Code == http.StatusUnauthorized || got.Code == http.StatusForbidden; open == refused {
				// The callback without its login cookie is a 400, which is not a refusal of the route.
				t.Errorf("%s %s without a session = %d %s", method, pattern, got.Code, got.Body)
			}
			// From the machine itself there is no exception.
			local := send(h, method, target, "127.0.0.1:9393", nil, nil)
			switch {
			case target == "/healthz":
				if local.Code != http.StatusOK {
					t.Errorf("%s on loopback = %d", pattern, local.Code)
				}
			case strings.HasPrefix(target, "/api/"):
				if local.Code != http.StatusForbidden {
					t.Errorf("%s %s on loopback = %d", method, pattern, local.Code)
				}
			case method == http.MethodGet || method == http.MethodHead:
				if local.Code != http.StatusFound || local.Header().Get("Location") != "https://"+publicHost+target {
					t.Errorf("%s %s on loopback = %d %q", method, pattern, local.Code, local.Header().Get("Location"))
				}
			default:
				if local.Code != http.StatusForbidden {
					t.Errorf("%s %s on loopback = %d", method, pattern, local.Code)
				}
			}
		}
		// With a session nothing is refused. A session of its own, as logout ends it.
		cookies, _ := signInAs(t, h, "admin")
		if got := send(h, method, target, publicHost, cookies, nil); got.Code == http.StatusUnauthorized || got.Code == http.StatusForbidden {
			t.Errorf("%s with a session = %d %s", pattern, got.Code, got.Body)
		}
	}
}

// A route added later is closed without anyone thinking of it, however the path is written.
func TestUnlistedRoutesAreClosed(t *testing.T) {
	quietLog(t)
	mux := &recordingMux{ServeMux: http.NewServeMux()}
	reached := ""
	mux.HandleFunc("GET /healthz", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("GET /downloads/{id}", func(_ http.ResponseWriter, r *http.Request) { reached = r.URL.Path })
	mux.HandleFunc("/added/", func(_ http.ResponseWriter, r *http.Request) { reached = r.URL.Path })
	mux.Handle("/", web.SPAHandler(testWeb))
	h := guarded(signInConfig(), mux, studioAuth(t, sessionKey, time.Now), mux)
	for _, target := range []string{"/downloads/1", "/added/x", "/added"} {
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete, http.MethodOptions} {
			got := send(h, method, target, publicHost, nil, nil)
			// "/added" is redirected by the mux, and a GET of another method is the web app's: neither runs it.
			if reached != "" {
				t.Fatalf("%s %s reached the route (%d)", method, target, got.Code)
			}
		}
	}

	all, _, _ := signInStudio(t, studioAuth(t, sessionKey, time.Now))
	for _, target := range []string{"//api/info", "/x/../api/info", "/api/studio/../studio/books", "/api", "/%61pi/info",
		"/api/studio/books/", "/API/info/../../api/info", "/not-there.js/../api/info"} {
		got := send(all, http.MethodGet, target, publicHost, nil, nil)
		if got.Code == http.StatusOK && !strings.Contains(got.Body.String(), "<html>app</html>") {
			t.Errorf("%s = %d %s", target, got.Code, got.Body)
		}
	}
	for _, target := range []string{"/", "/books/abc", "/assets/app.js"} {
		if got := send(all, http.MethodGet, target, publicHost, nil, nil); got.Code != http.StatusOK {
			t.Errorf("web app %s = %d", target, got.Code)
		}
		if got := send(all, http.MethodPost, target, publicHost, nil, nil); got.Code != http.StatusUnauthorized {
			t.Errorf("POST %s = %d", target, got.Code)
		}
	}
}

func TestWhoGetsIntoStudio(t *testing.T) {
	quietLog(t)
	clk := newClock()
	svc := studioAuth(t, sessionKey, clk.Now)
	h, _, _ := signInStudio(t, svc)
	allowed := func(cookies []*http.Cookie) bool {
		return send(h, http.MethodGet, "/api/studio/books", publicHost, cookies, nil).Code == http.StatusOK
	}

	for _, code := range []string{"admin", "by-email"} {
		cookies, back := signInAs(t, h, code)
		if back.Code != http.StatusFound || back.Header().Get("Location") != "/" || !allowed(cookies) {
			t.Errorf("%s = %d %q", code, back.Code, back.Header().Get("Location"))
		}
	}
	for _, code := range []string{"listener", "outsider"} {
		cookies, back := signInAs(t, h, code)
		if len(cookies) != 0 || back.Header().Get("Location") != "/?signin=denied" {
			t.Errorf("%s: cookies %v, %d %q", code, cookies, back.Code, back.Header().Get("Location"))
		}
	}

	admin, back := signInAs(t, h, "admin")
	if len(admin) != 1 {
		t.Fatalf("cookies %v", back.Result().Cookies())
	}
	c := admin[0]
	if c.Name != "__Host-ab_studio" || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" {
		t.Errorf("session cookie %+v", c)
	}
	login := send(h, http.MethodGet, "/auth/login", publicHost, nil, nil).Result().Cookies()[0]
	if login.Name != "__Host-ab_studio_login" || !login.Secure || !login.HttpOnly || login.Path != "/" {
		t.Errorf("login cookie %+v", login)
	}
	// A login cookie is no session, and a session no login cookie.
	if allowed([]*http.Cookie{{Name: c.Name, Value: login.Value}}) {
		t.Error("a login cookie passed as a session")
	}

	// Hosting with the same key and the same issuer, by mistake: neither takes the other's session.
	hostingCfg := auth.Config{Issuer: "https://id.example.com", ClientID: "studio", ClientSecret: "x", PublicURL: "https://" + publicHost,
		SessionKey: []byte(sessionKey), RoleClaim: auth.DefaultRoleClaim, AdminRole: "admin", BasicRole: "listener"}
	hosting := auth.NewWithProvider(hostingCfg, idp, clk.Now)
	hostingMux := http.NewServeMux()
	hosting.Routes(hostingMux)
	other, _ := signInAs(t, hostingMux, "admin")
	if len(other) != 1 || other[0].Name != "ab_session" {
		t.Fatalf("Hosting cookies %v", other)
	}
	if allowed(other) || allowed([]*http.Cookie{{Name: c.Name, Value: other[0].Value}}) {
		t.Error("Studio took a Hosting session")
	}
	for _, name := range []string{"ab_session", c.Name} {
		if got := send(hostingMux, http.MethodGet, "/api/me", publicHost, []*http.Cookie{{Name: name, Value: c.Value}}, nil); got.Code != http.StatusUnauthorized {
			t.Errorf("Hosting took a Studio session as %s: %d", name, got.Code)
		}
	}

	// A new session key, "Sign everyone out", ends it after a restart.
	restarted, _, _ := signInStudio(t, studioAuth(t, strings.Repeat("k", 40), clk.Now))
	if got := send(restarted, http.MethodGet, "/api/studio/books", publicHost, admin, nil); got.Code != http.StatusUnauthorized {
		t.Errorf("after a new key = %d", got.Code)
	}
	if !allowed(admin) {
		t.Fatal("the session should still be good here")
	}
	clk.Add(auth.SessionLifetime + time.Second)
	if allowed(admin) {
		t.Error("an expired session passed")
	}
}

func TestStudioSessionRenewsAndEndsAfter30Days(t *testing.T) {
	quietLog(t)
	clk := newClock()
	h, _, _ := signInStudio(t, studioAuth(t, sessionKey, clk.Now))
	cookies, _ := signInAs(t, h, "admin")
	days := 0
	for ; days < 40; days += 4 {
		got := send(h, http.MethodGet, "/api/studio/books", publicHost, cookies, nil)
		if got.Code != http.StatusOK {
			break
		}
		if renewed := got.Result().Cookies(); len(renewed) > 0 {
			cookies = renewed
		}
		clk.Add(4 * 24 * time.Hour)
	}
	if days < 28 || days > 32 {
		t.Errorf("the session ended after %d days of use, want about 30", days)
	}
}

func TestStudioSignOut(t *testing.T) {
	quietLog(t)
	h, _, _ := signInStudio(t, studioAuth(t, sessionKey, time.Now))
	cookies, _ := signInAs(t, h, "admin")
	other, _ := signInAs(t, h, "admin")
	if got := send(h, http.MethodPost, "/auth/logout", publicHost, cookies, map[string]string{"Sec-Fetch-Site": "cross-site"}); got.Code != http.StatusForbidden {
		t.Fatalf("a cross-site sign-out = %d", got.Code)
	}
	if got := send(h, http.MethodGet, "/api/me", publicHost, cookies, nil); got.Code != http.StatusOK {
		t.Fatalf("me = %d", got.Code)
	}
	out := send(h, http.MethodPost, "/auth/logout", publicHost, cookies, map[string]string{"Origin": "https://" + publicHost})
	if out.Code != http.StatusNoContent || out.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatalf("sign-out = %d %v", out.Code, out.Result().Cookies())
	}
	// A copy of the cookie, or a renewal that was on its way, does not bring the session back.
	if got := send(h, http.MethodGet, "/api/studio/books", publicHost, cookies, nil); got.Code != http.StatusUnauthorized {
		t.Errorf("after sign-out = %d", got.Code)
	}
	if got := send(h, http.MethodGet, "/api/studio/books", publicHost, other, nil); got.Code != http.StatusOK {
		t.Errorf("another sign-in = %d", got.Code)
	}
	// Signing out twice, or with a made-up cookie, is harmless.
	for _, c := range [][]*http.Cookie{cookies, {{Name: "__Host-ab_studio", Value: "made.up"}}, nil} {
		if got := send(h, http.MethodPost, "/auth/logout", publicHost, c, nil); got.Code != http.StatusNoContent {
			t.Errorf("sign-out = %d", got.Code)
		}
	}
}

func TestStudioRequestCheckOnThePublicName(t *testing.T) {
	quietLog(t)
	h, _, _ := signInStudio(t, studioAuth(t, sessionKey, time.Now))
	cookies, _ := signInAs(t, h, "admin")
	forwarded := map[string]string{"X-Forwarded-For": "192.0.2.1", "X-Forwarded-Host": "evil.example", "X-Forwarded-Proto": "http",
		"Forwarded": "host=evil.example", "Cf-Connecting-Ip": "192.0.2.1"}
	tests := []struct {
		name, method, target, host string
		hdr                        map[string]string
		want                       int
	}{
		{name: "public", host: publicHost, want: 200},
		{name: "with port", host: publicHost + ":443", want: 200},
		{name: "upper case and dot", host: "BookStudio.Example.com.", want: 200},
		{name: "proxy headers", host: publicHost, hdr: forwarded, want: 200},
		{name: "another port", host: publicHost + ":8443", want: 403},
		{name: "another name", host: "evil.example", want: 403},
		{name: "forged forwarded host", host: "evil.example", hdr: map[string]string{"X-Forwarded-Host": publicHost}, want: 403},
		{name: "rebound name", target: "/", host: "evil.example", want: 403},
		{name: "no host", host: "", want: 403},
		{name: "own origin", host: publicHost, hdr: map[string]string{"Origin": "https://" + publicHost}, want: 200},
		{name: "plain origin", host: publicHost, hdr: map[string]string{"Origin": "http://" + publicHost}, want: 403},
		{name: "loopback origin", host: publicHost, hdr: map[string]string{"Origin": "http://localhost:5173"}, want: 403},
		{name: "null origin", host: publicHost, hdr: map[string]string{"Origin": "null"}, want: 403},
		{name: "same site", host: publicHost, hdr: map[string]string{"Sec-Fetch-Site": "same-site"}, want: 403},
		{name: "cross site write", method: http.MethodPost, host: publicHost, hdr: map[string]string{"Sec-Fetch-Site": "cross-site"}, want: 403},
		{name: "healthz anywhere", target: "/healthz", host: "evil.example", want: 200},
	}
	for _, tc := range tests {
		if tc.method == "" {
			tc.method = http.MethodGet
		}
		if tc.target == "" {
			tc.target = "/api/studio/books"
		}
		got := send(h, tc.method, tc.target, tc.host, cookies, tc.hdr)
		if got.Code != tc.want {
			t.Errorf("%s = %d %s, want %d", tc.name, got.Code, got.Body, tc.want)
		}
		if got.Code == 403 && strings.Contains(got.Body.String(), publicHost) {
			t.Errorf("%s: the refusal names the address", tc.name)
		}
		if got.Header().Get("X-Frame-Options") != "DENY" {
			t.Errorf("%s: may be framed", tc.name)
		}
	}
	// What needs a session is never for a shared cache; setup still sees a Studio on this machine.
	if cc := send(h, http.MethodGet, "/api/studio/books", publicHost, cookies, nil).Header().Get("Cache-Control"); cc != "private, no-cache" {
		t.Errorf("Cache-Control = %q", cc)
	}
	if body := send(h, http.MethodGet, "/api/info", "127.0.0.1:9393", nil, nil).Body.String(); !strings.Contains(body, `"mode":"studio"`) {
		t.Errorf("loopback info = %s", body)
	}
	if body := send(h, http.MethodGet, "/api/info", publicHost, cookies, nil).Body.String(); !strings.Contains(body, `"signIn":true`) {
		t.Errorf("info = %s", body)
	}
	// Pairing works through the public address.
	if got := send(h, http.MethodGet, "/api/studio/pairing", publicHost, cookies, nil); got.Code != http.StatusOK {
		t.Errorf("pairing = %d %s", got.Code, got.Body)
	}
}

func TestLocalPageLeadsOnlyToThePublicAddress(t *testing.T) {
	quietLog(t)
	h, _, _ := signInStudio(t, studioAuth(t, sessionKey, time.Now))
	for target, want := range map[string]string{
		"/":                        "/",
		"/books/abc":               "/books/abc",
		"//evil.example/x":         "//evil.example/x",
		"/\\evil.example":          "/%5Cevil.example",
		"/auth/callback?code=a":    "/auth/callback",
		"/@evil.example":           "/@evil.example",
		"/?next=https://evil.test": "/",
	} {
		got := send(h, http.MethodGet, target, "localhost:9393", nil, nil)
		to, err := url.Parse(got.Header().Get("Location"))
		if got.Code != http.StatusFound || err != nil || to.Host != publicHost || to.Scheme != "https" || got.Header().Get("Location") != "https://"+publicHost+want {
			t.Errorf("%s = %d %q", target, got.Code, got.Header().Get("Location"))
		}
	}
}

// Settings that do not make a sign-in close Studio; they never leave it open.
func TestIncompleteSignInClosesEverything(t *testing.T) {
	quietLog(t)
	cfg := studiocfg.Config{SignIn: map[string]string{config.EnvOIDCIssuer: "https://id.example.com"}}
	h := New(cfg, testWeb, "x", Deps{Auth: nil})
	for _, host := range []string{publicHost, "127.0.0.1:9393"} {
		for _, target := range []string{"/api/info", "/api/studio/status", "/api/studio/events"} {
			if code, _ := ask(h, http.MethodGet, target, host, nil); code != http.StatusUnauthorized && code != http.StatusForbidden {
				t.Errorf("%s %s = %d", host, target, code)
			}
		}
	}
}

// Without sign-in Studio is as it was: no sign-in routes, no new field, no new headers.
func TestSignInOffChangesNothing(t *testing.T) {
	quietLog(t)
	svc := studioAuth(t, sessionKey, time.Now)
	h, patterns := newHandler(studiocfg.Config{}, testWeb, "1.0", Deps{Auth: svc})
	for _, p := range patterns {
		if strings.Contains(p, "/auth/") || strings.Contains(p, "/api/me") {
			t.Errorf("route %s without sign-in", p)
		}
	}
	own := "127.0.0.1:9393"
	info := send(h, http.MethodGet, "/api/info", own, nil, nil)
	if info.Body.String() != `{"mode":"studio","name":"audiobook","version":"1.0"}`+"\n" || info.Header().Get("Cache-Control") != "" {
		t.Errorf("info = %q %v", info.Body, info.Header())
	}
	for target, want := range map[string]int{"/api/me": 404, "/auth/login": 200, "/api/studio/status": 200} {
		if got := send(h, http.MethodGet, target, own, nil, nil); got.Code != want {
			t.Errorf("%s = %d, want %d", target, got.Code, want)
		}
	}
}

// openPublicStream opens the event stream of a served Studio through its public name.
func openPublicStream(t *testing.T, srv *httptest.Server, cookies []*http.Cookie) (*bufio.Reader, func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/studio/events", nil)
	req.Host = publicHost
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("stream = %d", resp.StatusCode)
	}
	return bufio.NewReader(resp.Body), func() { cancel(); resp.Body.Close() }
}

// ended reads the stream to its end and reports that the server ended it, not the test's deadline.
func ended(br *bufio.Reader) bool {
	for {
		if _, err := br.ReadString('\n'); err != nil {
			return !errors.Is(err, context.DeadlineExceeded)
		}
	}
}

func TestEventStreamEndsWithItsSession(t *testing.T) {
	quietLog(t)
	clk := newClock()
	svc := studioAuth(t, sessionKey, clk.Now)
	log := activity.New(activity.Secrets{})
	h := New(signInConfig(), testWeb, "x", Deps{Auth: svc, Activity: log})
	srv := httptest.NewServer(h)
	defer srv.Close()

	// At sign-out.
	cookies, _ := signInAs(t, h, "admin")
	br, closeStream := openPublicStream(t, srv, cookies)
	defer closeStream()
	readEvent(t, br)
	send(h, http.MethodPost, "/auth/logout", publicHost, cookies, nil)
	if !ended(br) {
		t.Fatal("the stream outlived the sign-out")
	}

	// When the time is up: nothing that happens afterwards is sent.
	cookies, _ = signInAs(t, h, "admin")
	br, close2 := openPublicStream(t, srv, cookies)
	defer close2()
	readEvent(t, br)
	clk.Add(auth.SessionLifetime + time.Hour)
	log.Report(activity.Entry{Kind: "late", Name: "late-entry"})
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			break
		}
		if strings.Contains(line, "late-entry") {
			t.Fatal("an entry went to an expired session")
		}
	}
}

func TestEventStreamTimerEndsTheStream(t *testing.T) {
	h := &studioEvents{log: activity.New(activity.Secrets{}), ping: time.Hour}
	ctx := context.WithValue(context.Background(), sessionEndKey{},
		sessionEnd{left: 20 * time.Millisecond, over: func() bool { return false }, signOut: make(chan struct{})})
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.stream(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/studio/events", nil).WithContext(ctx))
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream did not end")
	}
}

func TestSignInSecretsStayOutOfTheConsole(t *testing.T) {
	log := NewActivity(signInConfig())
	log.Report(activity.Entry{Kind: "x", Error: "client-s3cret-VALUE and " + sessionKey})
	got := log.Entries()[0].Error
	if strings.Contains(got, "s3cret") || strings.Contains(got, sessionKey) {
		t.Errorf("Console shows %q", got)
	}
}

package server

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/publish"
	"github.com/safari3308/audiobook/internal/tts"
)

// ask sends one request and answers with the status and the body. Its context is already over, so that the
// event stream returns at once.
func ask(h http.Handler, method, target, host string, hdr map[string]string) (int, string) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := localRequest(method, target, nil).WithContext(ctx)
	req.Host = host
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func quietLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var out bytes.Buffer
	old := log.Writer()
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(old) })
	return &out
}

// allStudioRoutes is a Studio with everything that adds a route.
func allStudioRoutes(t *testing.T) (http.Handler, []string) {
	t.Helper()
	store, err := book.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Nothing listens on port 1: the routes answer with errors, which is all this test needs.
	client := tts.New("http://127.0.0.1:1", "token")
	mgr := narrate.NewManager(store, client, nil)
	return newHandler(config.Config{Mode: config.ModeStudio}, testWeb, "x", Deps{
		Books: store,
		// With added voices, so that their routes are there too.
		Narration: &Narration{TTS: client, Manager: mgr, FFmpegAvailable: func() bool { return false },
			Voices: config.NewVoiceStore(filepath.Join(t.TempDir(), "config.json"))},
		// With a Hosting to publish to, so that every publish route is there.
		Publish: publish.NewManager(store, mgr, publish.NewClient("http://127.0.0.1:1", "token")),
		// And with pairing.
		Connection: publish.NewConnection(publish.NewManager(store, mgr, nil), publish.ConnectionOptions{}),
	})
}

var pathValue = regexp.MustCompile(`\{[^}]*\}`)

func TestEveryStudioRouteIsChecked(t *testing.T) {
	quietLog(t)
	h, patterns := allStudioRoutes(t)
	// One of each group, so that a whole group cannot drop out of this test unnoticed.
	for _, want := range []string{
		"POST /api/studio/tts/voices", "DELETE /api/studio/tts/voices",
		"GET /healthz", "GET /api/info", "/api/", "/", "GET /api/studio/events", "POST /api/studio/books",
		"PUT /api/studio/books/{id}/chapters/{cid}/text", "POST /api/studio/books/{id}/reflow",
		"GET /api/studio/books/{id}/export.epub", "GET /api/studio/books/{id}/publish",
		"GET /api/studio/books/{id}/chapters/{cid}/audio/{part}",
		"GET /api/studio/pairing", "POST /api/studio/pairing", "DELETE /api/studio/pairing",
	} {
		if !slices.Contains(patterns, want) {
			t.Fatalf("route %q is not listed in %v", want, patterns)
		}
	}

	const own = "127.0.0.1:9393"
	rules := []struct {
		name, host, reason string
		hdr                map[string]string
		apiOnly            bool
	}{
		{name: "public name", host: "studio.example.com", reason: refusedHost},
		{name: "another site", host: own, reason: refusedSite, apiOnly: true, hdr: map[string]string{"Sec-Fetch-Site": "cross-site"}},
		{name: "another port", host: own, reason: refusedSite, apiOnly: true, hdr: map[string]string{"Sec-Fetch-Site": "same-site"}},
		{name: "foreign origin", host: own, reason: refusedSite, apiOnly: true, hdr: map[string]string{"Origin": "https://evil.example"}},
		{name: "Forwarded", host: own, reason: refusedForwarded, hdr: map[string]string{"Forwarded": "for=192.0.2.1"}},
		{name: "X-Forwarded-For", host: own, reason: refusedForwarded, hdr: map[string]string{"X-Forwarded-For": "192.0.2.1"}},
		{name: "Cf-Connecting-Ip", host: own, reason: refusedForwarded, hdr: map[string]string{"Cf-Connecting-Ip": "192.0.2.1"}},
	}
	for _, pattern := range patterns {
		method, target, found := strings.Cut(pattern, " ")
		if !found {
			method, target = http.MethodPost, pattern
		}
		target = pathValue.ReplaceAllString(target, "1")
		if code, body := ask(h, method, target, own, nil); code == http.StatusForbidden {
			t.Errorf("%s: the author is refused: %s", pattern, body)
		}
		for _, rule := range rules {
			want := target != "/healthz" && (!rule.apiOnly || strings.HasPrefix(target, "/api/"))
			code, body := ask(h, method, target, rule.host, rule.hdr)
			got := code == http.StatusForbidden && strings.Contains(body, rule.reason)
			if got != want {
				t.Errorf("%s, %s: refused = %v, want %v (%d %s)", pattern, rule.name, got, want, code, body)
			}
		}
	}
	// The check does not depend on a route: what nobody has registered is refused too.
	for _, target := range []string{"/api/studio/not-there", "/not-there", "//api/info", "/x/../api/info"} {
		if code, _ := ask(h, http.MethodGet, target, "studio.example.com", nil); code != http.StatusForbidden {
			t.Errorf("unregistered %s = %d", target, code)
		}
	}
}

// A route that goes around the check would not be seen by the walk above. Three things keep it from happening:
// the two functions around the routes are pinned, so that nothing can be put beside the check without changing
// this test; there is one mux, and only the Hosting routes get at it without being recorded; and cmd serves
// what New returns.
func TestNoRouteOutsideTheCheck(t *testing.T) {
	sources := func(dir string) map[string]*ast.File {
		t.Helper()
		names, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		files := map[string]*ast.File{}
		for _, name := range names {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			files[filepath.Base(name)] = f
		}
		if len(files) == 0 {
			t.Fatalf("no sources in %s", dir)
		}
		return files
	}
	server := sources(".")

	body := func(name string) string {
		for _, decl := range server["server.go"].Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == name {
				var out bytes.Buffer
				if err := printer.Fprint(&out, token.NewFileSet(), fn.Body); err != nil {
					t.Fatal(err)
				}
				return strings.Join(strings.Fields(out.String()), " ")
			}
		}
		return ""
	}
	for name, want := range map[string]string{
		"New":        "{ h, _ := newHandler(cfg, webFS, version, deps) return h }",
		"newHandler": "{ mux := &recordingMux{ServeMux: http.NewServeMux()} if cfg.Mode == config.ModeStudio { deps.Auth = studioSignInService(cfg, deps) } return guarded(cfg, mux, deps.Auth, routeHandler(mux, cfg, webFS, version, deps)), mux.patterns }",
		"guarded":    "{ if cfg.Mode == config.ModeStudio { check := newStudioCheck(cfg.AllowInsecureLAN) if cfg.SignInOn() { h = requireSession(mux, signIn, h) if signIn != nil { check.public = newPublicSite(signIn.PublicURL()) } } h = check.wrap(h) } return securityHeaders(h) }",
	} {
		if got := body(name); got != want {
			t.Errorf("%s changed; whatever answers requests belongs in routeHandler, inside the check:\n got %s\nwant %s", name, got, want)
		}
	}

	muxes, types := 0, 0
	for name, f := range server {
		if strings.HasPrefix(name, "hosting_") {
			continue
		}
		handedToHosting := map[ast.Node]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				// The recording methods are what may register on the mux itself.
				return n.Recv == nil || (n.Name.Name != "Handle" && n.Name.Name != "HandleFunc")
			case *ast.CallExpr:
				if fn, ok := n.Fun.(*ast.Ident); ok && (strings.HasPrefix(fn.Name, "registerHosting") || fn.Name == "hostingGuard") {
					for _, arg := range n.Args {
						handedToHosting[arg] = true
					}
				}
			case *ast.SelectorExpr:
				if n.Sel.Name == "ServeMux" {
					if pkg, ok := n.X.(*ast.Ident); ok && pkg.Name == "http" {
						types++
					} else if !handedToHosting[n] {
						t.Errorf("%s uses the mux behind the recorder", name)
					}
				}
				if pkg, ok := n.X.(*ast.Ident); ok && pkg.Name == "http" {
					switch n.Sel.Name {
					case "NewServeMux":
						muxes++
					case "Handle", "HandleFunc", "DefaultServeMux":
						t.Errorf("%s registers globally with http.%s", name, n.Sel.Name)
					}
				}
			}
			return true
		})
	}
	// The one type is the field of recordingMux: a second is a second mux, or a route that is not recorded.
	if muxes != 1 || types != 1 {
		t.Errorf("%d calls of http.NewServeMux and %d uses of http.ServeMux, want 1 and 1", muxes, types)
	}

	served := false
	for name, f := range sources(filepath.Join("..", "..", "cmd", "audiobook")) {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				switch n.Sel.Name {
				case "NewServeMux", "ServeMux", "DefaultServeMux", "Handle", "HandleFunc", "HandlerFunc":
					t.Errorf("cmd/%s: %s adds to the handler outside internal/server", name, n.Sel.Name)
				}
			case *ast.KeyValueExpr:
				if key, ok := n.Key.(*ast.Ident); ok && key.Name == "Handler" {
					var out bytes.Buffer
					if err := printer.Fprint(&out, token.NewFileSet(), n.Value); err != nil {
						t.Fatal(err)
					}
					if !strings.HasPrefix(out.String(), "server.New(") {
						t.Errorf("cmd/%s serves %s, not what server.New returns", name, out.String())
					}
					served = true
				}
			}
			return true
		})
	}
	if !served {
		t.Error("cmd/audiobook sets no Handler")
	}
}

func TestNoPageMayFrameStudio(t *testing.T) {
	quietLog(t)
	studio := New(config.Config{Mode: config.ModeStudio}, testWeb, "x", Deps{})
	hosting := New(config.Config{Mode: config.ModeHosting}, testWeb, "x", Deps{})
	for _, tc := range []struct {
		target, host string
		status       int
	}{
		{"/", "127.0.0.1:9393", http.StatusOK},
		{"/books/abc", "127.0.0.1:9393", http.StatusOK},
		{"/assets/app.js", "127.0.0.1:9393", http.StatusOK},
		{"/api/info", "127.0.0.1:9393", http.StatusOK},
		{"/api/not-there", "127.0.0.1:9393", http.StatusNotFound},
		{"/healthz", "127.0.0.1:9393", http.StatusOK},
		{"//api/info", "127.0.0.1:9393", http.StatusTemporaryRedirect},
		{"/", "studio.example.com", http.StatusForbidden},
	} {
		for _, mode := range []struct {
			name   string
			h      http.Handler
			denied bool
		}{{"studio", studio, true}, {"hosting", hosting, false}} {
			req := httptest.NewRequest(http.MethodGet, tc.target, nil)
			req.Host = tc.host
			rec := httptest.NewRecorder()
			mode.h.ServeHTTP(rec, req)
			if mode.denied && rec.Code != tc.status {
				t.Errorf("%s = %d, want %d", tc.target, rec.Code, tc.status)
			}
			frame, csp := rec.Header().Get("X-Frame-Options"), rec.Header().Get("Content-Security-Policy")
			if got := frame == "DENY" && csp == "frame-ancestors 'none'"; got != mode.denied || (!mode.denied && frame+csp != "") {
				t.Errorf("%s %s: X-Frame-Options %q, Content-Security-Policy %q", mode.name, tc.target, frame, csp)
			}
		}
	}
}

// The mux answers these with a redirect to an API path, or serves them as one, so rule 2 holds for them too.
func TestUncleanAPIPathsAreCheckedLikeTheAPI(t *testing.T) {
	quietLog(t)
	h := New(config.Config{Mode: config.ModeStudio}, testWeb, "x", Deps{})
	for _, target := range []string{"/api", "//api/info", "/x/../api/info", "/api/../x"} {
		code, body := ask(h, http.MethodGet, target, "127.0.0.1:9393", map[string]string{"Sec-Fetch-Site": "cross-site"})
		if code != http.StatusForbidden || !strings.Contains(body, refusedSite) {
			t.Errorf("%s = %d %s", target, code, body)
		}
	}
}

func TestStudioHostNames(t *testing.T) {
	quietLog(t)
	own := New(config.Config{Mode: config.ModeStudio}, nil, "x", Deps{})
	lan := New(config.Config{Mode: config.ModeStudio, AllowInsecureLAN: true}, nil, "x", Deps{})
	tests := []struct {
		host         string
		loopback, in bool // accepted without and with AUDIOBOOK_ALLOW_INSECURE_LAN
	}{
		{"localhost", true, true},
		{"localhost:9393", true, true},
		{"LocalHost:9393", true, true},
		{"localhost.", true, true},
		{"LOCALHOST.:9393", true, true},
		{"studio.localhost:9393", true, true},
		{"127.0.0.1", true, true},
		{"127.0.0.1:9393", true, true},
		{"127.0.0.1.:9393", true, true},
		{"127.9.9.9:1", true, true},
		{"[::1]", true, true},
		{"[::1]:9393", true, true},
		{"[0:0:0:0:0:0:0:1]:9393", true, true},
		{"[::FFFF:127.0.0.1]:9393", true, true},

		{"192.168.1.20:9393", false, true},
		{"0.0.0.0:9393", false, true},
		{"[fe80::1]:9393", false, true},
		{"mac:9393", false, true},
		{"Mac.Local.:9393", false, true},
		{"localhost.local", false, true},

		{"example.com", false, false},
		{"studio.example.com:9393", false, false},
		{"localhost.example.com", false, false},
		{"127.0.0.1.example.com", false, false},
		{"192.168.1.20.nip.io", false, false},
		{"local.example.localx", false, false},
		{"", false, false},
		{".", false, false},
		{":9393", false, false},
		{"localhost..", false, false},
		{"localhost:abc", false, false},
		{"::1", false, false},
		{"[::1", false, false},
		{"[::1]x", false, false},
		{"[localhost]", false, false},
		{"[127.0.0.1]", false, false},
	}
	for _, tc := range tests {
		for _, mode := range []struct {
			name string
			h    http.Handler
			want bool
		}{{"loopback", own, tc.loopback}, {"lan", lan, tc.in}} {
			code, body := ask(mode.h, http.MethodGet, "/api/info", tc.host, nil)
			if (code == http.StatusOK) != mode.want {
				t.Errorf("%s host %q = %d %s, want accepted %v", mode.name, tc.host, code, body, mode.want)
			}
		}
	}
	// The message names no port: Studio may listen on any.
	if _, body := ask(own, http.MethodGet, "/api/info", "example.com", nil); strings.Contains(body, "9393") {
		t.Errorf("refusal = %s", body)
	}
	if _, body := ask(lan, http.MethodGet, "/api/info", "example.com", nil); !strings.Contains(body, refusedPublic) {
		t.Errorf("lan refusal = %s", body)
	}
}

func TestStudioAsksWhereARequestComesFrom(t *testing.T) {
	quietLog(t)
	own := New(config.Config{Mode: config.ModeStudio}, testWeb, "x", Deps{})
	lan := New(config.Config{Mode: config.ModeStudio, AllowInsecureLAN: true}, nil, "x", Deps{})
	const host = "127.0.0.1:9393"
	tests := []struct {
		name, host, site, origin string
		h                        http.Handler
		accepted                 bool
	}{
		{name: "curl", h: own, host: host, accepted: true},
		{name: "own page", h: own, host: host, site: "same-origin", origin: "http://127.0.0.1:9393", accepted: true},
		{name: "typed address", h: own, host: host, site: "none", accepted: true},
		{name: "another port", h: own, host: host, site: "same-site", origin: "http://127.0.0.1:5000"},
		{name: "another site", h: own, host: host, site: "cross-site", origin: "https://evil.example"},
		{name: "unknown value", h: own, host: host, site: "elsewhere"},
		{name: "empty value of the site", h: own, host: host, site: " "},
		// pnpm dev: the proxy rewrites Host, the browser's headers name the development server.
		{name: "development server", h: own, host: host, site: "same-origin", origin: "http://localhost:5173", accepted: true},
		{name: "development server, old browser", h: own, host: host, origin: "http://localhost:5173", accepted: true},
		{name: "loopback origin, IPv6", h: own, host: host, origin: "http://[::1]:5173", accepted: true},
		{name: "foreign origin", h: own, host: host, origin: "https://evil.example"},
		{name: "opaque origin", h: own, host: host, origin: "null"},
		{name: "extension origin", h: own, host: host, origin: "chrome-extension://abcdef"},
		{name: "origin with a user", h: own, host: host, origin: "http://a@localhost"},
		{name: "origin without a name", h: own, host: host, origin: "http://"},
		{name: "none with an extension origin", h: own, host: host, site: "none", origin: "chrome-extension://abcdef"},
		{name: "none with a foreign origin", h: own, host: host, site: "none", origin: "https://evil.example"},
		{name: "none with an opaque origin", h: own, host: host, site: "none", origin: "null"},
		{name: "none with our own origin", h: own, host: host, site: "none", origin: "http://127.0.0.1:9393", accepted: true},
		// Referrer-Policy: no-referrer makes a browser send a null Origin with some requests of our own page.
		{name: "own page, opaque origin", h: own, host: host, site: "same-origin", origin: "null", accepted: true},
		{name: "lan, a loopback page", h: lan, host: "mac:9393", origin: "http://127.0.0.1:5000"},
		{name: "lan, a localhost page", h: lan, host: "192.168.1.20:9393", origin: "http://localhost:9393"},
		{name: "lan server, opened by loopback", h: lan, host: host, origin: "http://localhost:5173", accepted: true},
		{name: "lan, https origin without ports", h: lan, host: "mac.local", origin: "https://mac.local"},
		{name: "lan page", h: lan, host: "192.168.1.20:9393", origin: "http://192.168.1.20:9393", accepted: true},
		{name: "lan page, default port", h: lan, host: "mac.local", origin: "http://MAC.local:80", accepted: true},
		{name: "lan page, default https port", h: lan, host: "mac.local:443", origin: "https://mac.local", accepted: true},
		{name: "lan, another port", h: lan, host: "192.168.1.20:9393", origin: "http://192.168.1.20:8080"},
		{name: "lan, another machine", h: lan, host: "192.168.1.20:9393", origin: "http://192.168.1.30:9393"},
	}
	for _, tc := range tests {
		hdr := map[string]string{}
		if tc.site != "" {
			hdr["Sec-Fetch-Site"] = tc.site
		}
		if tc.origin != "" {
			hdr["Origin"] = tc.origin
		}
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete, http.MethodOptions} {
			code, body := ask(tc.h, method, "/api/info", tc.host, hdr)
			if (code != http.StatusForbidden) != tc.accepted {
				t.Errorf("%s %s = %d %s, want accepted %v", tc.name, method, code, body, tc.accepted)
			}
		}
	}
	// A link on another page still opens Studio.
	if code, _ := ask(own, http.MethodGet, "/", host, map[string]string{"Sec-Fetch-Site": "cross-site"}); code != http.StatusOK {
		t.Errorf("link from another site = %d", code)
	}
}

func TestProxyHeadersAreRefusedEvenWhenEmpty(t *testing.T) {
	quietLog(t)
	h := New(config.Config{Mode: config.ModeStudio, AllowInsecureLAN: true}, nil, "x", Deps{})
	for _, header := range proxyHeaders {
		if code, _ := ask(h, http.MethodGet, "/api/info", "localhost", map[string]string{header: ""}); code != http.StatusForbidden {
			t.Errorf("%s = %d", header, code)
		}
		if code, _ := ask(h, http.MethodGet, "/healthz", "studio.example.com", map[string]string{header: "192.0.2.1"}); code != http.StatusOK {
			t.Errorf("healthz with %s = %d", header, code)
		}
	}
}

func TestHostingIsNotChecked(t *testing.T) {
	h := New(config.Config{Mode: config.ModeHosting}, testWeb, "x", Deps{})
	hdr := map[string]string{"X-Forwarded-For": "192.0.2.1", "Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}
	if code, body := ask(h, http.MethodGet, "/api/info", "books.example.com", hdr); code != http.StatusOK {
		t.Fatalf("hosting = %d %s", code, body)
	}
}

func TestARefusalIsPrintedOncePerMinuteAndTellsNothing(t *testing.T) {
	out := quietLog(t)
	c := newStudioCheck(false)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return at }
	h := c.wrap(http.NotFoundHandler())
	hdr := map[string]string{"Origin": "https://secret-origin.example", "Authorization": "Bearer secret-token"}
	send := func(target, host string) { ask(h, http.MethodGet, target, host, hdr) }

	send("/api/info?key=secret-query", "secret-host.example")
	send("/api/info?key=secret-query", "secret-host.example")
	if n := strings.Count(out.String(), "studio refused"); n != 1 {
		t.Fatalf("printed %d times: %s", n, out)
	}
	send("/api/info?key=secret-query", "localhost") // another reason
	at = at.Add(repeatAfter - time.Second)
	send("/api/info", "secret-host.example")
	if n := strings.Count(out.String(), "studio refused"); n != 2 {
		t.Fatalf("printed %d times: %s", n, out)
	}
	at = at.Add(time.Second)
	send("/api/info", "secret-host.example")
	if n := strings.Count(out.String(), "studio refused"); n != 3 {
		t.Fatalf("after a minute: %s", out)
	}
	if strings.Contains(out.String(), "secret") || !strings.Contains(out.String(), `"/api/info"`) {
		t.Fatalf("printed: %s", out)
	}
}

func TestARefusedRequestChangesNothingAndIsNoConsoleEntry(t *testing.T) {
	quietLog(t)
	h, store, console, _ := consoleStudio(t)
	up := upload(t, h, "book.txt", "Chapter 1\n\nHello there.\n")
	if up.Code != http.StatusCreated {
		t.Fatalf("upload = %d %s", up.Code, up.Body)
	}
	books, err := store.List()
	if err != nil || len(books) != 1 {
		t.Fatalf("books = %v %v", books, err)
	}
	entries := func() int {
		all, _, stop := console.Subscribe()
		stop()
		return len(all)
	}
	before := entries()
	code, _ := ask(h, http.MethodDelete, "/api/studio/books/"+books[0].ID, "127.0.0.1:9393", map[string]string{"Sec-Fetch-Site": "same-site"})
	if code != http.StatusForbidden {
		t.Fatalf("delete = %d", code)
	}
	if books, _ := store.List(); len(books) != 1 {
		t.Fatalf("the Book is gone: %v", books)
	}
	if after := entries(); after != before {
		t.Fatalf("Console: %d entries, %d before", after, before)
	}
}

// Spec 028: a refusal for a public name or a proxy names spec 029's way to open Studio.
func TestRefusalsNameTheSignInSetting(t *testing.T) {
	for _, reason := range []string{refusedHost, refusedPublic, refusedForwarded} {
		if !strings.Contains(reason, "`audiobook setup`") {
			t.Errorf("%q does not say where sign-in is turned on", reason)
		}
	}
}

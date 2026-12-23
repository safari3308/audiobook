package server

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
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
		Books:     store,
		Narration: &Narration{TTS: client, Manager: mgr, FFmpegAvailable: func() bool { return false }},
		// With a Hosting to publish to, so that every publish route is there.
		Publish: publish.NewManager(store, mgr, publish.NewClient("http://127.0.0.1:1", "token")),
	})
}

var pathValue = regexp.MustCompile(`\{[^}]*\}`)

func TestEveryStudioRouteIsChecked(t *testing.T) {
	quietLog(t)
	h, patterns := allStudioRoutes(t)
	// One of each group, so that a whole group cannot drop out of this test unnoticed.
	for _, want := range []string{
		"GET /healthz", "GET /api/info", "/api/", "/", "GET /api/studio/events", "POST /api/studio/books",
		"PUT /api/studio/books/{id}/chapters/{cid}/text", "POST /api/studio/books/{id}/reflow",
		"GET /api/studio/books/{id}/export.epub", "GET /api/studio/books/{id}/publish",
		"GET /api/studio/books/{id}/chapters/{cid}/audio/{part}",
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

// A route on a second mux would go around the check, and the walk above would not see it. So the package makes
// one mux, registers nothing globally, and Studio's files never name the mux type.
func TestNoRouteOutsideTheCheck(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	muxes := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "http" {
				switch sel.Sel.Name {
				case "NewServeMux":
					muxes++
				case "Handle", "HandleFunc", "DefaultServeMux":
					t.Errorf("%s registers globally with http.%s", name, sel.Sel.Name)
				case "ServeMux":
					if strings.HasPrefix(name, "studio_") {
						t.Errorf("%s: register Studio routes on a router, not on http.ServeMux", name)
					}
				}
			}
			return true
		})
	}
	if muxes != 1 {
		t.Errorf("%d calls of http.NewServeMux, want the one in newHandler", muxes)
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

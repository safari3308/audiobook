package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/safari3308/audiobook/internal/config"
)

var testWeb = fstest.MapFS{
	"index.html":    {Data: []byte("<html>app</html>")},
	"assets/app.js": {Data: []byte("console.log(1)")},
}

func do(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, localRequest(method, target, nil))
	return rec
}

func TestCommonRoutes(t *testing.T) {
	for _, mode := range []config.Mode{config.ModeStudio, config.ModeHosting} {
		t.Run(string(mode), func(t *testing.T) {
			h := New(config.Config{Mode: mode}, testWeb, "1.2.3", Deps{})

			rec := do(t, h, http.MethodGet, "/healthz")
			if rec.Code != 200 || rec.Body.String() != "ok" {
				t.Fatalf("healthz = %d %q", rec.Code, rec.Body.String())
			}

			rec = do(t, h, http.MethodGet, "/api/info")
			var info map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
				t.Fatal(err)
			}
			if rec.Code != 200 || info["mode"] != string(mode) || info["version"] != "1.2.3" || info["name"] != "audiobook" {
				t.Fatalf("info = %d %v", rec.Code, info)
			}
			if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Fatalf("X-Content-Type-Options = %q", got)
			}
			if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
				t.Fatalf("Referrer-Policy = %q", got)
			}
		})
	}
}

func TestModeSpecificRoutes(t *testing.T) {
	studio := New(config.Config{Mode: config.ModeStudio}, testWeb, "x", Deps{})
	hosting := New(config.Config{Mode: config.ModeHosting}, testWeb, "x", Deps{})

	if rec := do(t, studio, http.MethodGet, "/api/studio/status"); rec.Code != 200 {
		t.Fatalf("studio status on studio = %d", rec.Code)
	}
	if rec := do(t, hosting, http.MethodGet, "/api/hosting/status"); rec.Code != 200 {
		t.Fatalf("hosting status on hosting = %d", rec.Code)
	}
	if rec := do(t, hosting, http.MethodGet, "/api/studio/status"); rec.Code != 404 {
		t.Fatalf("studio route on hosting = %d, want 404", rec.Code)
	}
	if rec := do(t, studio, http.MethodGet, "/api/hosting/status"); rec.Code != 404 {
		t.Fatalf("hosting route on studio = %d, want 404", rec.Code)
	}
}

func TestUnknownAPIIsJSON404NotSPA(t *testing.T) {
	h := New(config.Config{Mode: config.ModeHosting}, testWeb, "x", Deps{})
	rec := do(t, h, http.MethodGet, "/api/nope")
	if rec.Code != 404 || !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if strings.Contains(rec.Body.String(), "<html>") {
		t.Fatal("API 404 must not return the SPA")
	}
}

func TestSPAServing(t *testing.T) {
	h := New(config.Config{Mode: config.ModeHosting}, testWeb, "x", Deps{})

	if rec := do(t, h, http.MethodGet, "/"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "app") {
		t.Fatalf("/ = %d %q", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, http.MethodGet, "/assets/app.js"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "console.log") {
		t.Fatalf("asset = %d %q", rec.Code, rec.Body.String())
	}
	rec := do(t, h, http.MethodGet, "/library/some/deep/route")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "<html>") {
		t.Fatalf("client route = %d %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("index must not be cached, got %q", rec.Header().Get("Cache-Control"))
	}
	if rec := do(t, h, http.MethodGet, "/assets"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "<html>") {
		t.Fatalf("directory path should fall back to index, got %d", rec.Code)
	}
}

func TestMissingAssetIs404AndAssetsAreCacheable(t *testing.T) {
	h := New(config.Config{Mode: config.ModeHosting}, testWeb, "x", Deps{})
	if rec := do(t, h, http.MethodGet, "/assets/old-hash.js"); rec.Code != 404 {
		t.Fatalf("missing asset = %d, want 404", rec.Code)
	}
	rec := do(t, h, http.MethodGet, "/assets/app.js")
	if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "immutable") {
		t.Fatalf("asset Cache-Control = %q", got)
	}
}

func TestPostToSPAIsNotServed(t *testing.T) {
	h := New(config.Config{Mode: config.ModeHosting}, testWeb, "x", Deps{})
	if rec := do(t, h, http.MethodPost, "/"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST / = %d, want 405", rec.Code)
	}
}

func TestMissingIndexIs404(t *testing.T) {
	h := New(config.Config{Mode: config.ModeHosting}, fstest.MapFS{}, "x", Deps{})
	if rec := do(t, h, http.MethodGet, "/anything"); rec.Code != 404 {
		t.Fatalf("got %d, want 404 without index.html", rec.Code)
	}
}

func TestNilWebFS(t *testing.T) {
	h := New(config.Config{Mode: config.ModeStudio}, nil, "x", Deps{})
	if rec := do(t, h, http.MethodGet, "/"); rec.Code != 404 {
		t.Fatalf("/ without web = %d, want 404", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/healthz"); rec.Code != 200 {
		t.Fatalf("healthz = %d", rec.Code)
	}
}

func TestPWAFilesAreServedForRevalidation(t *testing.T) {
	web := fstest.MapFS{
		"index.html":           {Data: []byte("<html>app</html>")},
		"sw.js":                {Data: []byte("self.skipWaiting()")},
		"manifest.webmanifest": {Data: []byte("{}")},
	}
	h := New(config.Config{Mode: config.ModeHosting}, web, "x", Deps{})
	sw := do(t, h, http.MethodGet, "/sw.js")
	if sw.Code != 200 || sw.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("sw.js = %d, Cache-Control %q", sw.Code, sw.Header().Get("Cache-Control"))
	}
	m := do(t, h, http.MethodGet, "/manifest.webmanifest")
	if m.Code != 200 || m.Header().Get("Content-Type") != "application/manifest+json" || m.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("manifest = %d, %q, %q", m.Code, m.Header().Get("Content-Type"), m.Header().Get("Cache-Control"))
	}
}

// localRequest is a request as the author's browser or curl sends it to Studio. httptest names example.com,
// which Studio refuses (spec 028).
func localRequest(method, target string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, target, body)
	r.Host = "127.0.0.1:9393"
	return r
}

package web

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

var testWeb = fstest.MapFS{
	"index.html":    {Data: []byte("<html>app</html>")},
	"assets/app.js": {Data: []byte("console.log(1)")},
}

func newTestHandler(webFS fs.FS, version, mode string, extra map[string]any) http.Handler {
	mux := http.NewServeMux()
	RegisterCommon(mux, version, mode, extra)
	RegisterFallback(mux, webFS)
	return SecurityHeaders(mux)
}

func do(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, target, nil)
	req.Host = "127.0.0.1:9393"
	h.ServeHTTP(rec, req)
	return rec
}

func TestCommonRoutes(t *testing.T) {
	for _, tc := range []struct {
		mode  string
		extra map[string]any
	}{
		{"studio", map[string]any{"signIn": true}},
		{"hosting", nil},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			h := newTestHandler(testWeb, "1.2.3", tc.mode, tc.extra)

			rec := do(t, h, http.MethodGet, "/healthz")
			if rec.Code != 200 || rec.Body.String() != "ok" {
				t.Fatalf("healthz = %d %q", rec.Code, rec.Body.String())
			}

			rec = do(t, h, http.MethodGet, "/api/info")
			var info map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
				t.Fatal(err)
			}
			if rec.Code != 200 || info["mode"] != tc.mode || info["version"] != "1.2.3" || info["name"] != "audiobook" {
				t.Fatalf("info = %d %v", rec.Code, info)
			}
			if tc.extra != nil && info["signIn"] != true {
				t.Fatalf("info extra missing = %v", info)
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

func TestUnknownAPIIsJSON404NotSPA(t *testing.T) {
	h := newTestHandler(testWeb, "x", "hosting", nil)
	rec := do(t, h, http.MethodGet, "/api/nope")
	if rec.Code != 404 || !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if strings.Contains(rec.Body.String(), "<html>") {
		t.Fatal("API 404 must not return the SPA")
	}
}

func TestSPAServing(t *testing.T) {
	h := newTestHandler(testWeb, "x", "hosting", nil)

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
	h := newTestHandler(testWeb, "x", "hosting", nil)
	if rec := do(t, h, http.MethodGet, "/assets/old-hash.js"); rec.Code != 404 {
		t.Fatalf("missing asset = %d, want 404", rec.Code)
	}
	rec := do(t, h, http.MethodGet, "/assets/app.js")
	if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "immutable") {
		t.Fatalf("asset Cache-Control = %q", got)
	}
}

func TestPostToSPAIsNotServed(t *testing.T) {
	h := newTestHandler(testWeb, "x", "hosting", nil)
	if rec := do(t, h, http.MethodPost, "/"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST / = %d, want 405", rec.Code)
	}
}

func TestMissingIndexIs404(t *testing.T) {
	h := newTestHandler(fstest.MapFS{}, "x", "hosting", nil)
	if rec := do(t, h, http.MethodGet, "/anything"); rec.Code != 404 {
		t.Fatalf("got %d, want 404 without index.html", rec.Code)
	}
}

func TestNilWebFS(t *testing.T) {
	h := newTestHandler(nil, "x", "studio", nil)
	if rec := do(t, h, http.MethodGet, "/"); rec.Code != 404 {
		t.Fatalf("/ without web = %d, want 404", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/healthz"); rec.Code != 200 {
		t.Fatalf("healthz = %d", rec.Code)
	}
}

func TestPWAFilesAreServedForRevalidation(t *testing.T) {
	files := fstest.MapFS{
		"index.html":           {Data: []byte("<html>app</html>")},
		"sw.js":                {Data: []byte("self.skipWaiting()")},
		"manifest.webmanifest": {Data: []byte("{}")},
	}
	h := newTestHandler(files, "x", "hosting", nil)
	sw := do(t, h, http.MethodGet, "/sw.js")
	if sw.Code != 200 || sw.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("sw.js = %d, Cache-Control %q", sw.Code, sw.Header().Get("Cache-Control"))
	}
	m := do(t, h, http.MethodGet, "/manifest.webmanifest")
	if m.Code != 200 || m.Header().Get("Content-Type") != "application/manifest+json" || m.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("manifest = %d, %q, %q", m.Code, m.Header().Get("Content-Type"), m.Header().Get("Cache-Control"))
	}
}

func TestJSONHelpers(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, http.StatusBadRequest, "bad input")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"error":"bad input"`) {
		t.Fatalf("WriteError = %d %s", rec.Code, rec.Body)
	}
	var dst struct {
		Name string `json:"name"`
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"ok"}`))
	if !DecodeJSON(rec, req, &dst) || dst.Name != "ok" {
		t.Fatalf("DecodeJSON failed: %d %s %+v", rec.Code, rec.Body, dst)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"unknown":1}`))
	if DecodeJSON(rec, req, &dst) || rec.Code != http.StatusBadRequest {
		t.Fatalf("DecodeJSON allowed unknown field: %d %s", rec.Code, rec.Body)
	}
}

func TestOriginHelpers(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/info", nil)
	req.Host = "127.0.0.1:9393"
	if FromAnotherSite(req) {
		t.Fatal("request without origin headers must be allowed")
	}
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if !FromAnotherSite(req) {
		t.Fatal("cross-site Sec-Fetch-Site must be refused")
	}
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if FromAnotherSite(req) {
		t.Fatal("same-origin Sec-Fetch-Site must be allowed")
	}
	if !IsLoopbackName("localhost") || !IsLoopbackName("127.0.0.1") || !IsLoopbackName("::1") || IsLoopbackName("example.com") {
		t.Fatal("IsLoopbackName returned unexpected result")
	}
	name, port, ok := SplitAuthority("[::1]:9393")
	if !ok || name != "::1" || port != "9393" {
		t.Fatalf("SplitAuthority = %q %q %v", name, port, ok)
	}
	if !IsOwnOrigin("http://localhost:5173", "127.0.0.1:9393") {
		t.Fatal("loopback dev proxy origin should be own")
	}
	if IsOwnOrigin("https://evil.example", "127.0.0.1:9393") {
		t.Fatal("foreign origin must not be own")
	}
}

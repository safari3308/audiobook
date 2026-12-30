package server_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/server/hosting"
	"github.com/safari3308/audiobook/internal/server/studio"
)

func TestModeSpecificRoutes(t *testing.T) {
	s := studio.New(studiocfg.Config{}, testWeb, "x", studio.Deps{})
	h := hosting.New(hostingcfg.Config{}, testWeb, "x", hosting.Deps{})

	if rec := do(t, s, http.MethodGet, "/api/studio/status"); rec.Code != 200 {
		t.Fatalf("studio status on studio = %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/api/hosting/status"); rec.Code != 200 {
		t.Fatalf("hosting status on hosting = %d", rec.Code)
	}
	for _, target := range []string{"/api/studio/status", "/api/studio/books", "/api/studio/events"} {
		if rec := do(t, h, http.MethodGet, target); rec.Code != 404 {
			t.Fatalf("%s on hosting = %d, want 404", target, rec.Code)
		}
	}
	if rec := do(t, h, http.MethodDelete, "/api/studio/console"); rec.Code != 404 {
		t.Fatalf("DELETE /api/studio/console on hosting = %d, want 404", rec.Code)
	}
	for _, target := range []string{"/api/hosting/status", "/api/library", "/api/progress", "/api/dictionary?lang=en&word=x"} {
		if rec := do(t, s, http.MethodGet, target); rec.Code != 404 {
			t.Fatalf("%s on studio = %d, want 404", target, rec.Code)
		}
	}
}

func TestHostingIsNotCheckedAndNotFramedDenied(t *testing.T) {
	h := hosting.New(hostingcfg.Config{}, testWeb, "x", hosting.Deps{})
	hdr := map[string]string{"X-Forwarded-For": "192.0.2.1", "Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}
	if code, body := ask(h, http.MethodGet, "/api/info", "books.example.com", hdr); code != http.StatusOK {
		t.Fatalf("hosting = %d %s", code, body)
	}
	for _, target := range []string{"/", "/books/abc", "/assets/app.js", "/api/info", "/api/not-there", "/healthz"} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Host = "127.0.0.1:9393"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if frame, csp := rec.Header().Get("X-Frame-Options"), rec.Header().Get("Content-Security-Policy"); frame+csp != "" {
			t.Errorf("hosting %s: X-Frame-Options %q, Content-Security-Policy %q", target, frame, csp)
		}
	}
}

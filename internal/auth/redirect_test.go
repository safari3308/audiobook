package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSignInAnswersAndOrigins(t *testing.T) {
	c, err := LoadStudioConfig(env(studioEnv()))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	NewWithProvider(*c, &fakeIdP{}, time.Now).Routes(mux)
	ask := func(method, target, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	for _, target := range []string{"/auth/login", "/auth/callback"} {
		if got := ask(http.MethodGet, target, "").Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s Cache-Control = %q", target, got)
		}
	}
	// Without Sec-Fetch-Site the Origin decides, scheme included.
	if got := ask(http.MethodPost, "/auth/logout", "http://bookstudio.example.com").Code; got != http.StatusForbidden {
		t.Errorf("plain-http origin = %d", got)
	}
	if got := ask(http.MethodPost, "/auth/logout", "https://bookstudio.example.com").Code; got != http.StatusNoContent {
		t.Errorf("own origin = %d", got)
	}
	for _, issuer := range []string{"http://localhost", "http://[::1]:9000"} {
		if err := validateHTTPS("issuer", issuer, false); err != nil {
			t.Errorf("%s: %v", issuer, err)
		}
	}
}

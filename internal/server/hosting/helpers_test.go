package hosting

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/auth"
)

func localRequest(method, target string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, target, body)
	r.Host = "127.0.0.1:9393"
	return r
}

func call(t *testing.T, h http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := localRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func hcall(h http.Handler, method, target, token string, body []byte, hdr map[string]string) *httptest.ResponseRecorder {
	req := localRequest(method, target, bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func shaHex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func adminCall(h http.Handler, method, path string, cookie *http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	req := localRequest(method, path, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func signIn(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	login := hcall(h, http.MethodGet, "/auth/login", "", nil, nil)
	state := strings.TrimPrefix(login.Header().Get("Location"), "https://id.example/authorize?state=")
	req := localRequest(http.MethodGet, "/auth/callback?code=c&state="+state, nil)
	for _, c := range login.Result().Cookies() {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		if c.Name == "ab_session" {
			return c
		}
	}
	t.Fatalf("no session: %d %s", rec.Code, rec.Body)
	return nil
}

func signInService(email string) *auth.Service {
	return auth.NewWithProvider(auth.Config{Issuer: "https://id.example", PublicURL: "https://books.example", RoleClaim: auth.DefaultRoleClaim,
		AdminRole: "admin", BasicRole: "listener", AdminEmails: []string{"boss@example.com"}, AllowedEmails: []string{"fan@example.com"},
		SessionKey: []byte("0123456789abcdef0123456789abcdef")},
		stubIdP{auth.Claims{Subject: email, Email: email, Name: "Ann", EmailVerified: true}}, time.Now)
}

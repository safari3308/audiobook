package hosting

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	"github.com/safari3308/audiobook/internal/library"
)

type notReadyLibrary struct {
	state string
}

func (n notReadyLibrary) State() string      { return n.state }
func (n notReadyLibrary) NotReadyErr() error { return &library.NotReadyError{State: n.state} }
func (n notReadyLibrary) List() ([]library.Summary, error) {
	return nil, n.NotReadyErr()
}
func (n notReadyLibrary) Get(string) (library.Info, error) {
	return library.Info{}, n.NotReadyErr()
}
func (n notReadyLibrary) Plan(string, []library.File, bool, string) (library.PlanResult, error) {
	return library.PlanResult{}, n.NotReadyErr()
}
func (n notReadyLibrary) Put(string, string, string, io.Reader) error { return n.NotReadyErr() }
func (n notReadyLibrary) Commit(string, library.Manifest, []library.File, bool, string) (library.Summary, error) {
	return library.Summary{}, n.NotReadyErr()
}
func (n notReadyLibrary) Delete(string) error                        { return n.NotReadyErr() }
func (n notReadyLibrary) Open(string, string) (io.ReadCloser, error) { return nil, n.NotReadyErr() }
func (n notReadyLibrary) Locate(string, string) (library.Location, error) {
	return library.Location{}, n.NotReadyErr()
}
func (n notReadyLibrary) GC(context.Context) error                             { return n.NotReadyErr() }
func (n notReadyLibrary) GCRequested() <-chan struct{}                         { return nil }
func (n notReadyLibrary) Stats() library.Stats                                 { return library.Stats{} }
func (n notReadyLibrary) Storages(context.Context) []library.StorageState      { return nil }
func (n notReadyLibrary) Freeing() map[string]int64                            { return nil }
func (n notReadyLibrary) Unread(string) bool                                   { return false }
func (n notReadyLibrary) AdminStorages(context.Context) []library.AdminStorage { return nil }
func (n notReadyLibrary) AdminBooks() ([]library.AdminBook, error)             { return nil, n.NotReadyErr() }

func TestNotReadyStatesReturn503WithCodeAndKeepHealthz200(t *testing.T) {
	for _, state := range []string{library.StateStarting, library.StateNone, library.StateLocked, library.StateUnreachable} {
		t.Run(state, func(t *testing.T) {
			cfg := hostingcfg.Config{Addr: "127.0.0.1:0", DevNoAuth: true}
			h := New(cfg, nil, "test", Deps{Library: notReadyLibrary{state: state}, PublishToken: "pub-tok"})

			// /healthz stays 200.
			req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("/healthz = %d, want 200", rec.Code)
			}

			// /api/hosting/status reports ready=false and state.
			req = httptest.NewRequest(http.MethodGet, "/api/hosting/status", nil)
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("/api/hosting/status = %d", rec.Code)
			}
			var st map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
				t.Fatal(err)
			}
			if st["ready"] != false || st["state"] != state {
				t.Fatalf("status = %+v", st)
			}

			// /api/me stays usable so an Admin can sign in and configure storage.
			req = httptest.NewRequest(http.MethodGet, "/api/me", nil)
			req.Host = "127.0.0.1:8080"
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("/api/me = %d, want 200", rec.Code)
			}

			wantCode := "library_" + state
			for _, tc := range []struct {
				method, path, body, auth string
			}{
				{http.MethodGet, "/api/library", "", ""},
				{http.MethodGet, "/api/library/books/111111111111", "", ""},
				{http.MethodGet, "/api/publish/v1/storages", "", "Bearer pub-tok"},
				{http.MethodGet, "/api/publish/v1/books", "", "Bearer pub-tok"},
				{http.MethodPost, "/api/publish/v1/books/111111111111/plan", `{"files":[]}`, "Bearer pub-tok"},
				{http.MethodGet, "/api/admin/storages", "", ""},
				{http.MethodGet, "/api/admin/storages/freeing", "", ""},
				{http.MethodGet, "/api/admin/books", "", ""},
			} {
				var body io.Reader
				if tc.body != "" {
					body = strings.NewReader(tc.body)
				}
				req = httptest.NewRequest(tc.method, tc.path, body)
				req.Host = "127.0.0.1:8080"
				if tc.auth != "" {
					req.Header.Set("Authorization", tc.auth)
				}
				rec = httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code != http.StatusServiceUnavailable {
					t.Errorf("%s %s: status = %d, want 503 (%s)", tc.method, tc.path, rec.Code, rec.Body.String())
					continue
				}
				var payload map[string]any
				if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil || payload["code"] != wantCode {
					t.Errorf("%s %s: body = %s, want code %q", tc.method, tc.path, rec.Body.String(), wantCode)
				}
			}
		})
	}
}

type readyFlapLibrary struct{ notReadyLibrary }

func (readyFlapLibrary) NotReadyErr() error { return nil }

func TestNotReadyTOCTOUReturns200Not500(t *testing.T) {
	cfg := hostingcfg.Config{Addr: "127.0.0.1:0", DevNoAuth: true}
	h := New(cfg, nil, "test", Deps{Library: readyFlapLibrary{notReadyLibrary{state: library.StateStarting}}, PublishToken: "pub-tok"})
	for _, tc := range []struct{ path, auth string }{
		{"/api/publish/v1/storages", "Bearer pub-tok"},
		{"/api/admin/storages", ""},
		{"/api/admin/storages/freeing", ""},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.Host = "127.0.0.1:8080"
		if tc.auth != "" {
			req.Header.Set("Authorization", tc.auth)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status = %d, want 200 (%s)", tc.path, rec.Code, rec.Body.String())
		}
	}
}

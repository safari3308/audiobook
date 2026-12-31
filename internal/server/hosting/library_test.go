package hosting

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/auth"
	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	"github.com/safari3308/audiobook/internal/library"
)

const (
	libBook = "aaaaaaaaaaaa"
	libChap = "111111111111"
)

// publishFixture publishes a one-chapter book into a filesystem Library.
func publishFixture(t *testing.T, lib library.Storage) {
	t.Helper()
	audio := []byte("0123456789abcdefghij")
	files := map[string][]byte{
		"chapters/" + libChap + ".json":  []byte(`{"id":"` + libChap + `","paragraphs":[]}`),
		"audio/" + libChap + "-01.m4a":   audio,
		"timing/" + libChap + "-01.json": []byte(`{"part":1,"sentences":[]}`),
		"cover.png":                      []byte("png"),
	}
	var list []library.File
	for p, b := range files {
		list = append(list, library.File{Path: p, Size: int64(len(b)), SHA256: shaHex(b)})
	}
	m := library.Manifest{ID: libBook, Title: "Dế Mèn", Author: "Tô Hoài", Language: "vi", Cover: "cover.png", DurationSeconds: 60,
		Chapters: []library.ChapterRef{{ID: libChap, Title: "Một", DurationSeconds: 60, Parts: []library.PartRef{
			{Index: 1, Audio: "audio/" + libChap + "-01.m4a", Timing: "timing/" + libChap + "-01.json", DurationSeconds: 60}}}}}
	plan, err := lib.Plan(libBook, list, false, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range plan.Need {
		if err := lib.Put(libBook, p, shaHex(files[p]), bytes.NewReader(files[p])); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := lib.Commit(libBook, m, list, false, ""); err != nil {
		t.Fatal(err)
	}
}

// lcall is hcall from a loopback host name, as a browser on the same machine sends it.
func lcall(h http.Handler, target string, hdr map[string]string) *httptest.ResponseRecorder {
	req := localRequest(http.MethodGet, target, nil)
	req.Host = "localhost:9292"
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestLibraryRejectsForeignHostWhileOpen(t *testing.T) {
	h := listenerHandler(t, true)
	for _, host := range []string{"evil.example", "evil.example:9292", "127.0.0.1.evil.example"} {
		req := localRequest(http.MethodGet, libraryBase, nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 403 {
			t.Errorf("%s = %d", host, rec.Code)
		}
	}
	for _, host := range []string{"localhost", "localhost:9292", "127.0.0.1:9292", "[::1]:9292"} {
		req := localRequest(http.MethodGet, libraryBase, nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Errorf("%s = %d", host, rec.Code)
		}
	}
}

func listenerHandler(t *testing.T, open bool) http.Handler {
	t.Helper()
	lib, err := library.NewStore(filepath.Join(t.TempDir(), "library"))
	if err != nil {
		t.Fatal(err)
	}
	publishFixture(t, lib)
	return New(hostingcfg.Config{DevNoAuth: open}, nil, "x", Deps{Library: lib})
}

func TestLibraryClosedWithoutSignIn(t *testing.T) {
	h := listenerHandler(t, false)
	for _, p := range []string{"", "/books/" + libBook, "/books/" + libBook + "/files/cover.png"} {
		rec := hcall(h, http.MethodGet, libraryBase+p, "", nil, nil)
		if rec.Code != 401 || !strings.Contains(rec.Body.String(), "sign-in") {
			t.Errorf("%q = %d %s", p, rec.Code, rec.Body)
		}
	}
}

func TestLibraryListManifestAndFiles(t *testing.T) {
	h := listenerHandler(t, true)

	rec := lcall(h, libraryBase, nil)
	var items []libraryItem
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil || rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(items) != 1 || items[0].Title != "Dế Mèn" || items[0].ChapterCount != 1 || items[0].Cover != "cover.png" || items[0].Language != "vi" {
		t.Fatalf("%+v", items)
	}

	rec = lcall(h, libraryBase+"/books/"+libBook, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"Một"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	// The phone keeps the manifest and only asks whether it changed.
	tag := rec.Header().Get("ETag")
	if tag == "" || rec.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("%v", rec.Header())
	}
	if rec := lcall(h, libraryBase+"/books/"+libBook, map[string]string{"If-None-Match": "W/" + tag}); rec.Code != 304 || rec.Body.Len() != 0 {
		t.Fatalf("unchanged manifest = %d, %d bytes", rec.Code, rec.Body.Len())
	}
	if rec := lcall(h, libraryBase+"/books/bbbbbbbbbbbb", nil); rec.Code != 404 {
		t.Fatalf("unknown book = %d", rec.Code)
	}

	audio := libraryBase + "/books/" + libBook + "/files/audio/" + libChap + "-01.m4a"
	rec = lcall(h, audio, nil)
	if rec.Code != 200 || rec.Body.String() != "0123456789abcdefghij" || rec.Header().Get("Content-Type") != "audio/mp4" || rec.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("%d %q %v", rec.Code, rec.Body, rec.Header())
	}
	rec = lcall(h, audio, map[string]string{"Range": "bytes=5-9"})
	if rec.Code != 206 || rec.Body.String() != "56789" || rec.Header().Get("Content-Range") != "bytes 5-9/20" {
		t.Fatalf("range: %d %q %v", rec.Code, rec.Body, rec.Header())
	}
	rec = lcall(h, libraryBase+"/books/"+libBook+"/files/timing/"+libChap+"-01.json", nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	rec = lcall(h, libraryBase+"/books/"+libBook+"/files/cover.png", nil)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "image/png") {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	for _, p := range []string{"book.json", "files.json", "../x", "audio/" + libChap + "-09.m4a", "notes.txt"} {
		if rec := lcall(h, libraryBase+"/books/"+libBook+"/files/"+p, nil); rec.Code != 404 && rec.Code != 400 && rec.Code != 301 && rec.Code != 307 {
			t.Errorf("%s = %d", p, rec.Code)
		}
	}
}

// redirectStore answers Locate with a presigned URL, like object storage.
type redirectStore struct{ library.Storage }

func (redirectStore) Locate(string, string) (library.Location, error) {
	return library.Location{URL: "https://bucket.example.com/blobs/abc?sig=x"}, nil
}

func TestLibraryFileRedirectsForObjectStorage(t *testing.T) {
	lib, _ := library.NewStore(filepath.Join(t.TempDir(), "library"))
	h := New(hostingcfg.Config{DevNoAuth: true}, nil, "x", Deps{Library: redirectStore{lib}})
	rec := lcall(h, libraryBase+"/books/"+libBook+"/files/cover.png", nil)
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "https://bucket.example.com/") ||
		!strings.Contains(rec.Header().Get("Cache-Control"), "private") {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
}

type stubIdP struct{ claims auth.Claims }

func (s stubIdP) AuthURL(_ context.Context, state, _, _ string) (string, error) {
	return "https://id.example/authorize?state=" + state, nil
}
func (s stubIdP) Exchange(context.Context, string, string, string) (auth.Claims, error) {
	return s.claims, nil
}

func TestLibraryWithSignIn(t *testing.T) {
	lib, err := library.NewStore(filepath.Join(t.TempDir(), "library"))
	if err != nil {
		t.Fatal(err)
	}
	publishFixture(t, lib)
	acfg := auth.Config{Issuer: "https://id.example", PublicURL: "https://books.example", RoleClaim: auth.DefaultRoleClaim,
		AdminRole: "admin", BasicRole: "listener", AllowedEmails: []string{"fan@x.com"}, SessionKey: []byte("0123456789abcdef0123456789abcdef")}
	svc := auth.NewWithProvider(acfg, stubIdP{auth.Claims{Subject: "u1", Email: "fan@x.com", EmailVerified: true}}, time.Now)
	h := New(hostingcfg.Config{}, nil, "x", Deps{Library: lib, Auth: svc})

	rec := hcall(h, http.MethodGet, libraryBase, "", nil, nil)
	if rec.Code != 401 || !strings.Contains(rec.Body.String(), "signin_required") {
		t.Fatalf("anonymous = %d %s", rec.Code, rec.Body)
	}
	login := hcall(h, http.MethodGet, "/auth/login", "", nil, nil)
	if login.Code != 302 {
		t.Fatalf("login = %d", login.Code)
	}
	var loginCookie *http.Cookie
	for _, c := range login.Result().Cookies() {
		loginCookie = c
	}
	state := strings.TrimPrefix(login.Header().Get("Location"), "https://id.example/authorize?state=")
	req := localRequest(http.MethodGet, "/auth/callback?code=c&state="+state, nil)
	req.AddCookie(loginCookie)
	cb := httptest.NewRecorder()
	h.ServeHTTP(cb, req)
	if cb.Code != 302 {
		t.Fatalf("callback = %d %s", cb.Code, cb.Body)
	}
	var session *http.Cookie
	for _, c := range cb.Result().Cookies() {
		if c.Name == "ab_session" {
			session = c
		}
	}
	req = localRequest(http.MethodGet, libraryBase, nil)
	req.AddCookie(session)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Dế Mèn") {
		t.Fatalf("signed in = %d %s", rec.Code, rec.Body)
	}
}

func TestMeWithoutSignIn(t *testing.T) {
	closed := listenerHandler(t, false)
	if rec := hcall(closed, http.MethodGet, "/api/me", "", nil, nil); rec.Code != 401 || !strings.Contains(rec.Body.String(), "signin_unavailable") {
		t.Fatalf("closed me = %d %s", rec.Code, rec.Body)
	}
	dev := listenerHandler(t, true)
	if rec := lcall(dev, "/api/me", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"role":"admin"`) {
		t.Fatalf("dev me = %d %s", rec.Code, rec.Body)
	}
	foreign := httptest.NewRecorder()
	dev.ServeHTTP(foreign, httptest.NewRequest(http.MethodGet, "/api/me", nil))
	if foreign.Code != 403 {
		t.Fatalf("dev me foreign host = %d", foreign.Code)
	}
}

func TestLibraryExposesSeries(t *testing.T) {
	lib, err := library.NewStore(filepath.Join(t.TempDir(), "library"))
	if err != nil {
		t.Fatal(err)
	}
	audio := []byte("0123456789abcdefghij")
	files := map[string][]byte{
		"chapters/" + libChap + ".json":  []byte(`{"id":"` + libChap + `","paragraphs":[]}`),
		"audio/" + libChap + "-01.m4a":   audio,
		"timing/" + libChap + "-01.json": []byte(`{"part":1,"sentences":[]}`),
	}
	var list []library.File
	for p, b := range files {
		list = append(list, library.File{Path: p, Size: int64(len(b)), SHA256: shaHex(b)})
	}
	m := library.Manifest{
		ID: libBook, Title: "Book 0.5", Author: "A", Language: "en",
		Series: "Saga", SeriesIndex: 0.5, DurationSeconds: 60,
		Chapters: []library.ChapterRef{{ID: libChap, Title: "One", DurationSeconds: 60, Parts: []library.PartRef{
			{Index: 1, Audio: "audio/" + libChap + "-01.m4a", Timing: "timing/" + libChap + "-01.json", DurationSeconds: 60}}}},
	}
	plan, err := lib.Plan(libBook, list, false, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range plan.Need {
		if err := lib.Put(libBook, p, shaHex(files[p]), bytes.NewReader(files[p])); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := lib.Commit(libBook, m, list, false, ""); err != nil {
		t.Fatal(err)
	}
	h := New(hostingcfg.Config{DevNoAuth: true}, nil, "x", Deps{Library: lib})

	rec := lcall(h, libraryBase, nil)
	var items []libraryItem
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil || rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(items) != 1 || items[0].Series != "Saga" || items[0].SeriesIndex != 0.5 {
		t.Fatalf("items = %+v", items)
	}

	rec = lcall(h, libraryBase+"/books/"+libBook, nil)
	var got library.Manifest
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got.Series != "Saga" || got.SeriesIndex != 0.5 {
		t.Fatalf("manifest = %+v", got)
	}
}

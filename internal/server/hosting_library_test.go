package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/config"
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
	plan, err := lib.Plan(libBook, list, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range plan.Need {
		if err := lib.Put(libBook, p, shaHex(files[p]), bytes.NewReader(files[p])); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := lib.Commit(libBook, m, list, false); err != nil {
		t.Fatal(err)
	}
}

func listenerHandler(t *testing.T, open bool) http.Handler {
	t.Helper()
	lib, err := library.NewStore(filepath.Join(t.TempDir(), "library"))
	if err != nil {
		t.Fatal(err)
	}
	publishFixture(t, lib)
	return New(config.Config{Mode: config.ModeHosting, DevNoAuth: open}, nil, "x", Deps{Library: lib})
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

	rec := hcall(h, http.MethodGet, libraryBase, "", nil, nil)
	var items []libraryItem
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil || rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(items) != 1 || items[0].Title != "Dế Mèn" || items[0].ChapterCount != 1 || items[0].Cover != "cover.png" || items[0].Language != "vi" {
		t.Fatalf("%+v", items)
	}

	rec = hcall(h, http.MethodGet, libraryBase+"/books/"+libBook, "", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"Một"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := hcall(h, http.MethodGet, libraryBase+"/books/bbbbbbbbbbbb", "", nil, nil); rec.Code != 404 {
		t.Fatalf("unknown book = %d", rec.Code)
	}

	audio := libraryBase + "/books/" + libBook + "/files/audio/" + libChap + "-01.m4a"
	rec = hcall(h, http.MethodGet, audio, "", nil, nil)
	if rec.Code != 200 || rec.Body.String() != "0123456789abcdefghij" || rec.Header().Get("Content-Type") != "audio/mp4" || rec.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("%d %q %v", rec.Code, rec.Body, rec.Header())
	}
	rec = hcall(h, http.MethodGet, audio, "", nil, map[string]string{"Range": "bytes=5-9"})
	if rec.Code != 206 || rec.Body.String() != "56789" || rec.Header().Get("Content-Range") != "bytes 5-9/20" {
		t.Fatalf("range: %d %q %v", rec.Code, rec.Body, rec.Header())
	}
	rec = hcall(h, http.MethodGet, libraryBase+"/books/"+libBook+"/files/timing/"+libChap+"-01.json", "", nil, nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	rec = hcall(h, http.MethodGet, libraryBase+"/books/"+libBook+"/files/cover.png", "", nil, nil)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "image/png") {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	for _, p := range []string{"book.json", "files.json", "../x", "audio/" + libChap + "-09.m4a", "notes.txt"} {
		if rec := hcall(h, http.MethodGet, libraryBase+"/books/"+libBook+"/files/"+p, "", nil, nil); rec.Code != 404 && rec.Code != 400 && rec.Code != 301 && rec.Code != 307 {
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
	h := New(config.Config{Mode: config.ModeHosting, DevNoAuth: true}, nil, "x", Deps{Library: redirectStore{lib}})
	rec := hcall(h, http.MethodGet, libraryBase+"/books/"+libBook+"/files/cover.png", "", nil, nil)
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "https://bucket.example.com/") ||
		!strings.Contains(rec.Header().Get("Cache-Control"), "private") {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
}

func TestLibraryRoutesNotInStudio(t *testing.T) {
	studio, _ := studioHandler(t)
	if rec := hcall(studio, http.MethodGet, libraryBase, "", nil, nil); rec.Code != 404 {
		t.Fatalf("studio exposes the listener library: %d", rec.Code)
	}
}

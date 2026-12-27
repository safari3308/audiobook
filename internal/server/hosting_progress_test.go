package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/progress"
)

func progressHandler(t *testing.T) http.Handler {
	t.Helper()
	lib, err := library.NewStore(filepath.Join(t.TempDir(), "library"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := progress.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return New(config.Config{Mode: config.ModeHosting, DevNoAuth: true}, nil, "x", Deps{Library: lib, Progress: store})
}

func put(h http.Handler, id, body, contentType string) *httptest.ResponseRecorder {
	req := localRequest(http.MethodPut, "/api/progress/"+id, strings.NewReader(body))
	req.Host = "localhost:9292"
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const saveBody = `{"revision":%REV%,"device":"phone","stopped":{"chapterId":"cccccccccccc","part":1,"offset":12.5,"sentenceId":"s1","sentenceIndex":2},"interaction":{"chapterId":"cccccccccccc","part":1,"offset":3,"sentenceIndex":0}}`

func TestProgressRoutes(t *testing.T) {
	h := progressHandler(t)
	id := "aaaaaaaaaaaa"

	if rec := lcall(h, "/api/progress/"+id, nil); rec.Code != 404 {
		t.Fatalf("empty = %d", rec.Code)
	}
	if rec := lcall(h, "/api/progress/nope", nil); rec.Code != 400 {
		t.Fatalf("bad id = %d", rec.Code)
	}
	rec := put(h, id, strings.ReplaceAll(saveBody, "%REV%", "0"), "application/json")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("first put = %d %s", rec.Code, rec.Body)
	}
	var p progress.Progress
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if p.Revision != 1 || p.Stopped.Offset != 12.5 || p.Interaction.Offset != 3 {
		t.Fatalf("%+v", p)
	}
	if rec := lcall(h, "/api/progress/"+id, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"revision":1`) {
		t.Fatalf("get = %d %s", rec.Code, rec.Body)
	}
	if rec := lcall(h, "/api/progress", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), id) {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}

	stale := put(h, id, strings.ReplaceAll(saveBody, "%REV%", "0"), "application/json; charset=utf-8")
	if stale.Code != 409 || !strings.Contains(stale.Body.String(), `"current"`) || !strings.Contains(stale.Body.String(), `"revision":1`) {
		t.Fatalf("stale = %d %s", stale.Code, stale.Body)
	}
	if ok := put(h, id, strings.ReplaceAll(saveBody, "%REV%", "1"), "application/json"); ok.Code != 200 || !strings.Contains(ok.Body.String(), `"revision":2`) {
		t.Fatalf("second = %d %s", ok.Code, ok.Body)
	}
}

func TestProgressRejectsBadRequests(t *testing.T) {
	h := progressHandler(t)
	id := "aaaaaaaaaaaa"
	good := strings.ReplaceAll(saveBody, "%REV%", "0")
	cases := map[string]struct {
		id, body, ct string
		want         int
	}{
		"text/plain (cross-site simple request)": {id, good, "text/plain", 415},
		"no content type":                        {id, good, "", 415},
		"not json":                               {id, "nope", "application/json", 400},
		"unknown field":                          {id, `{"revision":0,"device":"d","admin":true}`, "application/json", 400},
		"trailing data":                          {id, good + good, "application/json", 400},
		"invalid place":                          {id, `{"revision":0,"device":"d","stopped":{"chapterId":"x","part":1}}`, "application/json", 400},
		"bad book id":                            {"zzz", good, "application/json", 400},
		"too large":                              {id, `{"revision":0,"device":"` + strings.Repeat("a", 5000) + `"}`, "application/json", 400},
	}
	for name, c := range cases {
		if rec := put(h, c.id, c.body, c.ct); rec.Code != c.want {
			t.Errorf("%s = %d %s, want %d", name, rec.Code, rec.Body, c.want)
		}
	}
}

func TestProgressNeedsSignIn(t *testing.T) {
	lib, _ := library.NewStore(filepath.Join(t.TempDir(), "library"))
	store, _ := progress.Open(filepath.Join(t.TempDir(), "app.db"))
	t.Cleanup(func() { _ = store.Close() })
	closed := New(config.Config{Mode: config.ModeHosting}, nil, "x", Deps{Library: lib, Progress: store})
	if rec := hcall(closed, http.MethodGet, "/api/progress", "", nil, nil); rec.Code != 401 {
		t.Fatalf("closed = %d", rec.Code)
	}
	studio := New(config.Config{Mode: config.ModeStudio}, nil, "x", Deps{})
	if rec := hcall(studio, http.MethodGet, "/api/progress", "", nil, nil); rec.Code != 404 {
		t.Fatalf("studio = %d", rec.Code)
	}
}

func TestProgressListSaysWhereThePlacesAre(t *testing.T) {
	lib, err := library.NewStore(filepath.Join(t.TempDir(), "library"))
	if err != nil {
		t.Fatal(err)
	}
	publishFixture(t, lib)
	store, err := progress.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	h := New(config.Config{Mode: config.ModeHosting, DevNoAuth: true}, nil, "x", Deps{Library: lib, Progress: store})

	// Past the end of the Part, and in a Chapter the Book does not have.
	body := `{"revision":0,"device":"phone","stopped":{"chapterId":"` + libChap + `","part":1,"offset":75,"sentenceIndex":0},` +
		`"interaction":{"chapterId":"222222222222","part":1,"offset":3,"sentenceIndex":0}}`
	if rec := put(h, libBook, body, "application/json"); rec.Code != 200 {
		t.Fatalf("put = %d %s", rec.Code, rec.Body)
	}
	unpublished := "bbbbbbbbbbbb"
	if rec := put(h, unpublished, strings.ReplaceAll(saveBody, "%REV%", "0"), "application/json"); rec.Code != 200 {
		t.Fatalf("put = %d %s", rec.Code, rec.Body)
	}
	other := progress.Save{Device: "d", Stopped: &progress.Place{ChapterID: libChap, Part: 1}}
	if _, err := store.Put(context.Background(), "someone-else", "cccccccccccc", other); err != nil {
		t.Fatal(err)
	}

	rec := lcall(h, "/api/progress", nil)
	var items []struct {
		progress.Progress
		Book *progressBook `json:"book"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil || rec.Code != 200 {
		t.Fatalf("list = %d %s %v", rec.Code, rec.Body, err)
	}
	if len(items) != 2 {
		t.Fatalf("another Listener's record is listed: %s", rec.Body)
	}
	for _, it := range items {
		switch it.BookID {
		case unpublished:
			if it.Book != nil || it.Stopped == nil {
				t.Errorf("unpublished = %s", rec.Body)
			}
		case libBook:
			want := library.PlaceAt{ChapterTitle: "Một", ChapterNumber: 1, ChapterSeconds: 60, BookSeconds: 60, ChapterDurationSeconds: 60}
			b := it.Book
			if b == nil || b.DurationSeconds != 60 || b.ChapterCount != 1 || b.LastAudioChapterNumber != 1 || b.AudioLater || b.Stopped == nil || *b.Stopped != want || b.Interaction != nil {
				t.Errorf("published = %s", rec.Body)
			}
			if it.Stopped.Offset != 75 || it.Interaction == nil || it.Revision != 1 {
				t.Errorf("the record changed: %s", rec.Body)
			}
		}
	}
	if one := lcall(h, "/api/progress/"+libBook, nil); strings.Contains(one.Body.String(), `"book":`) {
		t.Errorf("one record has a book: %s", one.Body)
	}
}

type brokenLibrary struct{ library.Storage }

func (brokenLibrary) Get(string) (library.Info, error) { return library.Info{}, errors.New("disk") }

func TestProgressListSurvivesABrokenBook(t *testing.T) {
	if got := publishedPlaces(brokenLibrary{}, progress.Progress{BookID: libBook}); got != nil {
		t.Fatalf("%+v", got)
	}
}

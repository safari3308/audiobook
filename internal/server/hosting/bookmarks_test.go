package hosting

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/bookmark"
	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/progress"
)

const (
	bookmarksURL  = "/api/bookmarks/aaaaaaaaaaaa"
	bookmarkWords = "zebra lantern made up"
	bookmarkKey   = `"chapterId":"cccccccccccc","sentenceId":"abcd1234-3","start":2,"text":"` + bookmarkWords + `"`
	addBookmark   = `{"add":[{` + bookmarkKey + `,"sentenceIndex":3,"createdAt":"2026-12-01T10:00:00.000Z"}],"remove":[]}`
	removeIt      = `{"add":[],"remove":[{` + bookmarkKey + `}]}`
)

func bookmarkStores(t *testing.T) (library.Storage, *progress.Store, *bookmark.Store) {
	t.Helper()
	lib, err := library.NewStore(filepath.Join(t.TempDir(), "library"))
	if err != nil {
		t.Fatal(err)
	}
	prog, err := progress.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = prog.Close() })
	marks, err := bookmark.NewStore(prog.DB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return lib, prog, marks
}

func bookmarkCall(h http.Handler, method, target, body, contentType string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := localRequest(method, target, strings.NewReader(body))
	req.Host = "localhost:9292"
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func held(t *testing.T, rec *httptest.ResponseRecorder) int {
	t.Helper()
	var got bookmarkAnswer
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "private, no-store" || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("answer = %d %s", rec.Code, rec.Body)
	}
	return len(got.Bookmarks)
}

func TestBookmarkRoutesBelongToTheirListener(t *testing.T) {
	lib, _, marks := bookmarkStores(t)
	hosting := func(email string) (http.Handler, *http.Cookie) {
		h := New(config.Config{Mode: config.ModeHosting}, nil, "x", Deps{Library: lib, Bookmarks: marks, Auth: signInService(email)})
		return h, signIn(t, h)
	}
	ann, annCookie := hosting("boss@example.com")
	bob, bobCookie := hosting("fan@example.com")

	if n := held(t, bookmarkCall(ann, "POST", bookmarksURL, addBookmark, "application/json", annCookie)); n != 1 {
		t.Fatalf("added %d", n)
	}
	rec := bookmarkCall(ann, "GET", bookmarksURL, "", "", annCookie)
	if held(t, rec) != 1 || !strings.Contains(rec.Body.String(), `"createdAt":"2026-12-01T10:00:00Z"`) || !strings.Contains(rec.Body.String(), bookmarkKey[:20]) {
		t.Fatalf("get = %s", rec.Body)
	}
	if held(t, bookmarkCall(bob, "GET", bookmarksURL, "", "", bobCookie)) != 0 {
		t.Fatal("another Listener reads it")
	}
	held(t, bookmarkCall(bob, "POST", bookmarksURL, removeIt, "application/json", bobCookie))
	if held(t, bookmarkCall(ann, "GET", bookmarksURL, "", "", annCookie)) != 1 {
		t.Fatal("another Listener removed it")
	}
	for _, method := range []string{"GET", "POST"} {
		if rec := bookmarkCall(ann, method, bookmarksURL, addBookmark, "application/json", nil); rec.Code != 401 || strings.Contains(rec.Body.String(), bookmarkWords) {
			t.Fatalf("signed out %s = %d %s", method, rec.Code, rec.Body)
		}
	}
	if held(t, bookmarkCall(ann, "POST", bookmarksURL, removeIt, "application/json; charset=utf-8", annCookie)) != 0 {
		t.Fatal("not removed")
	}
}

func TestBookmarkRoutesRejectBadRequestsAndLogNothing(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	lib, prog, marks := bookmarkStores(t)
	h := New(config.Config{Mode: config.ModeHosting, DevNoAuth: true}, nil, "x", Deps{Library: lib, Bookmarks: marks})

	many := `{"remove":[` + strings.TrimSuffix(strings.Repeat("{"+bookmarkKey+"},", bookmark.MaxChanges+1), ",") + `]}`
	padded := addBookmark + strings.Repeat(" ", maxBookmarkBody)
	huge := `{"add":[],"remove":[` + strings.Repeat(" ", maxBookmarkBody) + `]}`
	cases := map[string]struct {
		url, body, ct string
		want          int
	}{
		"text/plain (cross-site simple request)": {bookmarksURL, addBookmark, "text/plain", 415},
		"no content type":                        {bookmarksURL, addBookmark, "", 415},
		"not json":                               {bookmarksURL, bookmarkWords, "application/json", 400},
		"unknown field":                          {bookmarksURL, `{"add":[],"note":"` + bookmarkWords + `"}`, "application/json", 400},
		"unknown field of a removal":             {bookmarksURL, `{"remove":[{` + bookmarkKey + `,"sentenceIndex":3}]}`, "application/json", 400},
		"two values":                             {bookmarksURL, removeIt + removeIt, "application/json", 400},
		"over the body limit":                    {bookmarksURL, huge, "application/json", 400},
		"padded over the body limit":             {bookmarksURL, padded, "application/json", 400},
		"too many changes":                       {bookmarksURL, many, "application/json", 400},
		"added and removed":                      {bookmarksURL, `{"add":[{` + bookmarkKey + `}],"remove":[{` + bookmarkKey + `}]}`, "application/json", 400},
		"bad book id":                            {"/api/bookmarks/nope", addBookmark, "application/json", 400},
	}
	for name, c := range cases {
		rec := bookmarkCall(h, "POST", c.url, c.body, c.ct, nil)
		if rec.Code != c.want || strings.Contains(rec.Body.String(), bookmarkWords) {
			t.Errorf("%s = %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := bookmarkCall(h, "GET", "/api/bookmarks/nope", "", "", nil); rec.Code != 400 {
		t.Errorf("bad book id = %d", rec.Code)
	}
	if held(t, bookmarkCall(h, "GET", bookmarksURL, "", "", nil)) != 0 {
		t.Error("a refused request stored something")
	}
	held(t, bookmarkCall(h, "POST", bookmarksURL, addBookmark, "application/json", nil))
	if err := prog.Close(); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"GET", "POST"} {
		if rec := bookmarkCall(h, method, bookmarksURL, addBookmark, "application/json", nil); rec.Code != 500 || strings.Contains(rec.Body.String(), bookmarkWords) {
			t.Errorf("closed %s = %d %s", method, rec.Code, rec.Body)
		}
	}
	if strings.Contains(logged.String(), "zebra") {
		t.Errorf("words in the log: %s", logged.String())
	}
}

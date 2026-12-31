package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
)

func doJSON(t *testing.T, h http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, bytes.NewBufferString(body))
	req.Host = "127.0.0.1:9393"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestUpdateMetadataSeries(t *testing.T) {
	h, store, _, _ := consoleStudio(t)
	m, err := store.Create(book.NewBook{
		Title:    "One",
		Author:   "Author",
		Language: "en",
		Chapters: []book.NewChapter{{Title: "Ch 1", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Hello."}}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	rec := doJSON(t, h, http.MethodPut, "/api/studio/books/"+m.ID, `{"title":"One","author":"Author","language":"en","series":"Epic","seriesIndex":0.5}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", rec.Code, rec.Body)
	}
	var sum bookSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &sum); err != nil {
		t.Fatal(err)
	}
	if sum.Series != "Epic" || sum.SeriesIndex != 0.5 {
		t.Fatalf("sum = %+v", sum)
	}

	// Omitting series keeps it intact.
	rec = doJSON(t, h, http.MethodPut, "/api/studio/books/"+m.ID, `{"title":"One","author":"Author","language":"en"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT omit = %d %s", rec.Code, rec.Body)
	}
	sum = bookSummary{}
	_ = json.Unmarshal(rec.Body.Bytes(), &sum)
	if sum.Series != "Epic" || sum.SeriesIndex != 0.5 {
		t.Fatalf("omitted series changed: %+v", sum)
	}

	// Negative index is rejected.
	rec = doJSON(t, h, http.MethodPut, "/api/studio/books/"+m.ID, `{"title":"One","language":"en","series":"Epic","seriesIndex":-2}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("negative index = %d %s", rec.Code, rec.Body)
	}

	// Clearing series normalizes index to 0 and omits both from JSON.
	rec = doJSON(t, h, http.MethodPut, "/api/studio/books/"+m.ID, `{"title":"One","language":"en","series":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear series = %d %s", rec.Code, rec.Body)
	}
	if bytes.Contains(rec.Body.Bytes(), []byte(`"series"`)) || bytes.Contains(rec.Body.Bytes(), []byte(`"seriesIndex"`)) {
		t.Fatalf("cleared series still in JSON: %s", rec.Body)
	}
}

func TestSplitBookEndpoint(t *testing.T) {
	h, store, log, _ := consoleStudio(t)
	m, err := store.Create(book.NewBook{
		Title:    "Omnibus",
		Author:   "Author",
		Language: "en",
		Chapters: []book.NewChapter{
			{Title: "Ch 1", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "One."}}},
			{Title: "Ch 2", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Two."}}},
			{Title: "Ch 3", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Three."}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	leaveOut := book.LeaveOut
	if _, err := store.UpdateChapter(m.ID, m.Chapters[1].ID, nil, &leaveOut); err != nil {
		t.Fatal(err)
	}

	var mark int64
	// Defaults: skipLeaveOut=true, addIntroduction=true.
	body := `{"parts":[` +
		`{"title":"Vol 1","startChapterId":"` + m.Chapters[0].ID + `","endChapterId":"` + m.Chapters[1].ID + `","series":"Saga","seriesIndex":1},` +
		`{"title":"Vol 2","startChapterId":"` + m.Chapters[2].ID + `","endChapterId":"` + m.Chapters[2].ID + `","series":"Saga","seriesIndex":2}` +
		`]}`
	rec := doJSON(t, h, http.MethodPost, "/api/studio/books/"+m.ID+"/split-book", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST split-book = %d %s", rec.Code, rec.Body)
	}
	var resp struct {
		Books []bookSummary `json:"books"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Books) != 2 || resp.Books[0].Series != "Saga" || resp.Books[0].SeriesIndex != 1 || resp.Books[0].ChapterCount != 2 {
		t.Fatalf("unexpected books = %+v", resp.Books)
	}
	if e := only(t, log, &mark); e.Kind != KindSplitBook || e.BookID != m.ID || e.Count != 2 {
		t.Fatalf("console entry = %+v", e)
	}

	// Explicit false flags keep LeaveOut and omit Introduction.
	body = `{"skipLeaveOut":false,"addIntroduction":false,"parts":[` +
		`{"title":"Raw","startChapterId":"` + m.Chapters[0].ID + `","endChapterId":"` + m.Chapters[1].ID + `"}` +
		`]}`
	rec = doJSON(t, h, http.MethodPost, "/api/studio/books/"+m.ID+"/split-book", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST split-book false flags = %d %s", rec.Code, rec.Body)
	}
	resp.Books = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if len(resp.Books) != 1 || resp.Books[0].ChapterCount != 2 {
		t.Fatalf("raw book = %+v", resp.Books)
	}
	if e := only(t, log, &mark); e.Kind != KindSplitBook || e.Count != 1 {
		t.Fatalf("console entry = %+v", e)
	}

	// Invalid JSON returns 400.
	if rec := doJSON(t, h, http.MethodPost, "/api/studio/books/"+m.ID+"/split-book", `{bad`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json = %d", rec.Code)
	}
	// Invalid part returns 400 and logs failed entry.
	if rec := doJSON(t, h, http.MethodPost, "/api/studio/books/"+m.ID+"/split-book", `{"parts":[]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty parts = %d", rec.Code)
	}
	if e := only(t, log, &mark); e.Kind != KindSplitBook || e.State != stateFailed {
		t.Fatalf("failed entry = %+v", e)
	}
	// Missing book returns 404.
	if rec := doJSON(t, h, http.MethodPost, "/api/studio/books/deadbeef0000/split-book", `{"parts":[{"title":"A","startChapterId":"`+m.Chapters[0].ID+`","endChapterId":"`+m.Chapters[0].ID+`"}]}`); rec.Code != http.StatusNotFound {
		t.Fatalf("missing book = %d %s", rec.Code, rec.Body)
	}
}

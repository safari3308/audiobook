package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/config"
)

func studioHandler(t *testing.T) (http.Handler, *book.Store) {
	t.Helper()
	store, err := book.NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	return New(config.Config{Mode: config.ModeStudio}, nil, "x", Deps{Books: store}), store
}

func upload(t *testing.T, h http.Handler, filename, content string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("note", "ignored")
	if filename != "" {
		fw, _ := mw.CreateFormFile("file", filename)
		_, _ = fw.Write([]byte(content))
	}
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/studio/books", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func call(t *testing.T, h http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const story = "Chương 1: Mở đầu\n\nTôi đi học. Trời mưa.\n\nĐoạn hai của chương.\n\nChương 2: Tiếp\n\nHết chương hai.\n"

// removeIntroduction deletes the Introduction a new import gets, for tests about the book's own Chapters.
func removeIntroduction(t *testing.T, h http.Handler, id string) {
	t.Helper()
	var d bookDetail
	_ = json.Unmarshal(call(t, h, http.MethodGet, "/api/studio/books/"+id, "").Body.Bytes(), &d)
	if len(d.Chapters) == 0 || d.Chapters[0].Kind != book.KindIntroduction {
		t.Fatalf("a new import starts with an Introduction: %+v", d.Chapters)
	}
	if rec := call(t, h, http.MethodDelete, "/api/studio/books/"+id+"/chapters/"+d.Chapters[0].ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete introduction = %d %s", rec.Code, rec.Body)
	}
}

func uploadStory(t *testing.T, h http.Handler) bookDetail {
	t.Helper()
	rec := upload(t, h, "story.txt", story)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload = %d %s", rec.Code, rec.Body)
	}
	var sum bookSummary
	_ = json.Unmarshal(rec.Body.Bytes(), &sum)
	removeIntroduction(t, h, sum.ID)
	rec = call(t, h, http.MethodGet, "/api/studio/books/"+sum.ID, "")
	var d bookDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil || rec.Code != 200 {
		t.Fatalf("get = %d %s", rec.Code, rec.Body)
	}
	return d
}

func TestStudioRoutesOnlyInStudioAndWithStore(t *testing.T) {
	store, _ := book.NewStore(filepath.Join(t.TempDir(), "b"))
	hosting := New(config.Config{Mode: config.ModeHosting}, nil, "x", Deps{Books: store})
	if rec := call(t, hosting, http.MethodGet, "/api/studio/books", ""); rec.Code != 404 {
		t.Fatalf("hosting must not expose studio books, got %d", rec.Code)
	}
	noStore := New(config.Config{Mode: config.ModeStudio}, nil, "x", Deps{})
	if rec := call(t, noStore, http.MethodGet, "/api/studio/books", ""); rec.Code != 404 {
		t.Fatalf("studio without a store = %d", rec.Code)
	}
}

func TestUploadListGetAndMetadata(t *testing.T) {
	h, _ := studioHandler(t)
	if rec := call(t, h, http.MethodGet, "/api/studio/books", ""); rec.Body.String() != "[]\n" {
		t.Fatalf("empty list = %q", rec.Body)
	}
	d := uploadStory(t, h)
	if d.Title != "story" || d.Language != "vi" || d.ChapterCount != 2 || len(d.Chapters) != 2 || d.HasCover {
		t.Fatalf("detail = %+v", d)
	}
	if d.Chapters[0].Title != "Chương 1: Mở đầu" || d.Chapters[0].Paragraphs != 3 {
		t.Fatalf("chapter stat = %+v", d.Chapters[0])
	}

	rec := call(t, h, http.MethodGet, "/api/studio/books", "")
	var list []bookSummary
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list) != 1 || list[0].ID != d.ID {
		t.Fatalf("list = %+v", list)
	}

	rec = call(t, h, http.MethodPut, "/api/studio/books/"+d.ID, `{"title":"Dế Mèn","author":"Tô Hoài","language":"en"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"title":"Dế Mèn"`) {
		t.Fatalf("update = %d %s", rec.Code, rec.Body)
	}
	if rec = call(t, h, http.MethodPut, "/api/studio/books/"+d.ID, `{"title":"","language":"en"}`); rec.Code != 400 {
		t.Fatalf("empty title = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodPut, "/api/studio/books/"+d.ID, `{"title":"x","language":"en","bogus":1}`); rec.Code != 400 {
		t.Fatalf("unknown field = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodPut, "/api/studio/books/"+d.ID, `not json`); rec.Code != 400 {
		t.Fatalf("bad json = %d", rec.Code)
	}
}

func TestUploadErrors(t *testing.T) {
	h, _ := studioHandler(t)
	if rec := upload(t, h, "", ""); rec.Code != 400 {
		t.Fatalf("no file = %d", rec.Code)
	}
	if rec := upload(t, h, "x.docx", "docx"); rec.Code != 400 || !strings.Contains(rec.Body.String(), "unsupported") {
		t.Fatalf("pdf = %d %s", rec.Code, rec.Body)
	}
	if rec := upload(t, h, "bad.epub", "not a zip"); rec.Code != 400 {
		t.Fatalf("bad epub = %d", rec.Code)
	}
	if rec := call(t, h, http.MethodPost, "/api/studio/books", "plain"); rec.Code != 400 {
		t.Fatalf("not multipart = %d", rec.Code)
	}
	if rec := call(t, h, http.MethodGet, "/api/studio/books", ""); rec.Body.String() != "[]\n" {
		t.Fatal("failed uploads must not create books")
	}
}

func TestChapterOperations(t *testing.T) {
	h, _ := studioHandler(t)
	d := uploadStory(t, h)
	base := "/api/studio/books/" + d.ID + "/chapters/"
	c1, c2 := d.Chapters[0].ID, d.Chapters[1].ID

	rec := call(t, h, http.MethodGet, base+c1, "")
	var ch book.OpenChapter
	_ = json.Unmarshal(rec.Body.Bytes(), &ch)
	if rec.Code != 200 || len(ch.Paragraphs) != 3 || ch.Title != "Chương 1: Mở đầu" {
		t.Fatalf("chapter = %d %+v", rec.Code, ch)
	}

	if rec = call(t, h, http.MethodPatch, base+c2, `{"title":"Hai","excluded":true}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"excluded":true`) {
		t.Fatalf("patch = %d %s", rec.Code, rec.Body)
	}
	if rec = call(t, h, http.MethodPatch, base+c2, `{"title":" "}`); rec.Code != 400 {
		t.Fatalf("blank title = %d", rec.Code)
	}

	if rec = call(t, h, http.MethodPost, base+c1+"/split", `{"paragraph":2,"title":"Phần 2"}`); rec.Code != 201 {
		t.Fatalf("split = %d %s", rec.Code, rec.Body)
	}
	if rec = call(t, h, http.MethodPost, base+c1+"/split-many", `{"paragraphs":[0]}`); rec.Code != 400 {
		t.Fatalf("bad split-many = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodPost, base+c1+"/split", `{"paragraph":0}`); rec.Code != 400 {
		t.Fatalf("bad split = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodPost, base+c1+"/merge-next", ""); rec.Code != 204 {
		t.Fatalf("merge = %d %s", rec.Code, rec.Body)
	}
	if rec = call(t, h, http.MethodPost, base+c2+"/merge-next", ""); rec.Code != 400 {
		t.Fatalf("merge last = %d", rec.Code)
	}

	if rec = call(t, h, http.MethodPut, base+c1+"/paragraphs/1", `{"text":"Câu sửa. Câu hai."}`); rec.Code != 204 {
		t.Fatalf("edit = %d %s", rec.Code, rec.Body)
	}
	if rec = call(t, h, http.MethodPut, base+c1+"/paragraphs/1", `{"text":" "}`); rec.Code != 400 {
		t.Fatalf("empty edit = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodPut, base+c1+"/paragraphs/x", `{"text":"a"}`); rec.Code != 400 {
		t.Fatalf("bad index = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodPut, base+c1+"/paragraphs/-1", `{"text":"a"}`); rec.Code != 400 {
		t.Fatalf("negative index = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodPut, base+c1+"/paragraphs/1", `{`); rec.Code != 400 {
		t.Fatalf("bad body = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodDelete, base+c1+"/paragraphs/1", ""); rec.Code != 204 {
		t.Fatalf("delete paragraph = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodDelete, base+c1+"/paragraphs/x", ""); rec.Code != 400 {
		t.Fatalf("delete bad index = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodDelete, base+c1+"/paragraphs/99", ""); rec.Code != 404 {
		t.Fatalf("delete missing = %d", rec.Code)
	}
}

func TestNotFoundAndTraversalIDs(t *testing.T) {
	h, _ := studioHandler(t)
	d := uploadStory(t, h)
	for _, target := range []string{
		"/api/studio/books/aaaaaaaaaaaa",
		"/api/studio/books/..%2f..%2fetc",
		"/api/studio/books/aaaaaaaaaaaa/cover",
		"/api/studio/books/" + d.ID + "/cover",
		"/api/studio/books/" + d.ID + "/chapters/aaaaaaaaaaaa",
		"/api/studio/books/" + d.ID + "/chapters/..%2fbook",
	} {
		if rec := call(t, h, http.MethodGet, target, ""); rec.Code != 404 {
			t.Errorf("GET %s = %d, want 404", target, rec.Code)
		}
	}
	if rec := call(t, h, http.MethodDelete, "/api/studio/books/aaaaaaaaaaaa", ""); rec.Code != 404 {
		t.Fatalf("delete unknown = %d", rec.Code)
	}
}

func TestDeleteBook(t *testing.T) {
	h, _ := studioHandler(t)
	d := uploadStory(t, h)
	if rec := call(t, h, http.MethodDelete, "/api/studio/books/"+d.ID, ""); rec.Code != 204 {
		t.Fatalf("delete = %d", rec.Code)
	}
	if rec := call(t, h, http.MethodGet, "/api/studio/books/"+d.ID, ""); rec.Code != 404 {
		t.Fatalf("after delete = %d", rec.Code)
	}
}

func TestCoverIsServed(t *testing.T) {
	h, store := studioHandler(t)
	m, err := store.Create(book.NewBook{
		Title: "t", Language: "en", Cover: &book.Cover{Ext: ".png", Data: []byte("\x89PNG")},
		Chapters: []book.NewChapter{{Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Hello."}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := call(t, h, http.MethodGet, "/api/studio/books/"+m.ID+"/cover", "")
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "image/png") {
		t.Fatalf("cover = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestInternalErrorsAreNotLeaked(t *testing.T) {
	rec := httptest.NewRecorder()
	writeStoreError(rec, errTooLarge)
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "too large") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestUploadTooLarge(t *testing.T) {
	rec := httptest.NewRecorder()
	writeUploadError(rec, errTooLarge)
	if rec.Code != 413 {
		t.Fatalf("code = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	writeUploadError(rec, &http.MaxBytesError{Limit: 1})
	if rec.Code != 413 {
		t.Fatalf("max bytes code = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	writeUploadError(rec, http.ErrBodyNotAllowed)
	if rec.Code != 400 {
		t.Fatalf("other error code = %d", rec.Code)
	}
}

func TestSplitManyEndpoint(t *testing.T) {
	h, _ := studioHandler(t)
	d := uploadStory(t, h)
	url := "/api/studio/books/" + d.ID + "/chapters/" + d.Chapters[0].ID + "/split-many"
	// The first chapter has a heading and two body paragraphs; both can start a chapter, the last one too.
	rec := call(t, h, http.MethodPost, url, `{"paragraphs":[1,2]}`)
	var out struct {
		Created []struct{ ID, Title string }
		Skipped int
	}
	if rec.Code != 201 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Created) != 2 || out.Skipped != 0 || out.Created[0].Title != "Tôi đi học. Trời mưa." {
		t.Fatalf("split-many = %d %s", rec.Code, rec.Body)
	}
}

func TestCoverEndpoints(t *testing.T) {
	h, _ := studioHandler(t)
	var created struct{ ID string }
	rec := upload(t, h, "story.txt", story)
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
		t.Fatalf("upload = %d %s", rec.Code, rec.Body)
	}
	url := "/api/studio/books/" + created.ID + "/cover"
	if rec = call(t, h, http.MethodGet, url, ""); rec.Code != 404 {
		t.Fatalf("no cover yet = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodPut, url, "not a jpeg"); rec.Code != 400 {
		t.Fatalf("bad cover = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodPut, url, strings.Repeat("x", book.MaxCoverBytes+10)); rec.Code != 413 {
		t.Fatalf("big cover = %d", rec.Code)
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 40, 60)), nil)
	if rec = call(t, h, http.MethodPut, url, buf.String()); rec.Code != 204 {
		t.Fatalf("put cover = %d %s", rec.Code, rec.Body)
	}
	if rec = call(t, h, http.MethodGet, url, ""); rec.Code != 200 || rec.Body.Len() != buf.Len() {
		t.Fatalf("get cover = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodDelete, url, ""); rec.Code != 204 {
		t.Fatalf("delete cover = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodGet, url, ""); rec.Code != 404 {
		t.Fatalf("after delete = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodDelete, "/api/studio/books/aaaaaaaaaaaa/cover", ""); rec.Code != 404 {
		t.Fatalf("unknown book = %d", rec.Code)
	}
}

func TestBulkSplitEndpoints(t *testing.T) {
	h, store := studioHandler(t)
	d := uploadStory(t, h)
	base := "/api/studio/books/" + d.ID
	rec := call(t, h, http.MethodPost, base+"/scan", `{"pattern":"^chương \\d+"}`)
	var scan struct {
		Chapters []struct {
			ID      string
			Matches []struct{ Paragraph, Number int }
		}
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &scan) != nil {
		t.Fatalf("scan = %d %s", rec.Code, rec.Body)
	}
	if rec = call(t, h, http.MethodPost, base+"/scan", `{"pattern":"("}`); rec.Code != 400 {
		t.Fatalf("bad pattern = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodPost, base+"/scan", `{"pattern":"zzzz"}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"chapters":[]`) {
		t.Fatalf("no match = %d %s", rec.Code, rec.Body)
	}
	cid := d.Chapters[0].ID
	if rec = call(t, h, http.MethodPost, base+"/split-bulk", `{"cuts":[{"chapter":"`+cid+`","paragraphs":[0]}]}`); rec.Code != 400 {
		t.Fatalf("bad cut = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodPost, base+"/split-bulk", `{"cuts":[{"chapter":"`+cid+`","paragraphs":[1]}]}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"created":1`) {
		t.Fatalf("split-bulk = %d %s", rec.Code, rec.Body)
	}
	if rec = call(t, h, http.MethodGet, base, ""); !strings.Contains(rec.Body.String(), `"undoSplit":true`) {
		t.Fatalf("detail = %s", rec.Body)
	}
	if rec = call(t, h, http.MethodPost, base+"/split-bulk/undo", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"restored":1`) {
		t.Fatalf("undo = %d %s", rec.Code, rec.Body)
	}
	if rec = call(t, h, http.MethodPost, base+"/split-bulk/undo", ""); rec.Code != 404 {
		t.Fatalf("second undo = %d", rec.Code)
	}

	// While narration runs for the book, bulk changes are refused.
	mux := http.NewServeMux()
	registerStudioBooks(mux, store, studioJobs{narrating: func(string) bool { return true }})
	for _, target := range []string{"/split-bulk", "/split-bulk/undo"} {
		req := httptest.NewRequest(http.MethodPost, base+target, strings.NewReader(`{"cuts":[]}`))
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != 409 {
			t.Errorf("%s while narrating = %d", target, rr.Code)
		}
	}
}

func TestMetadataContributorsAndCredits(t *testing.T) {
	h, store := studioHandler(t)
	m, err := store.Create(book.NewBook{Title: "T", Language: "vi", Chapters: []book.NewChapter{
		{Title: "Một", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Tôi đi học."}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	url := "/api/studio/books/" + m.ID
	body := `{"title":"T","author":"A","language":"vi","contributors":[{"name":"Dịch giả","role":"trl"}],"credits":"Nguồn: x"}`
	if rec := call(t, h, http.MethodPut, url, body); rec.Code != 200 {
		t.Fatalf("put = %d %s", rec.Code, rec.Body)
	}
	var d struct {
		Contributors []book.Contributor `json:"contributors"`
		Credits      string             `json:"credits"`
	}
	rec := call(t, h, http.MethodGet, url, "")
	_ = json.Unmarshal(rec.Body.Bytes(), &d)
	if len(d.Contributors) != 1 || d.Contributors[0].Role != "trl" || d.Credits != "Nguồn: x" {
		t.Fatalf("detail = %+v", d)
	}
	// Omitting them keeps them; a bad role is a 400.
	_ = call(t, h, http.MethodPut, url, `{"title":"T2","author":"A","language":"vi"}`)
	rec = call(t, h, http.MethodGet, url, "")
	d.Contributors = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &d)
	if len(d.Contributors) != 1 {
		t.Fatalf("omitted fields lost the contributors: %+v", d)
	}
	if rec := call(t, h, http.MethodPut, url, `{"title":"T","language":"vi","contributors":[{"name":"X","role":"zzz"}]}`); rec.Code != 400 {
		t.Fatalf("bad role = %d", rec.Code)
	}
	// A Book without any has an empty list, not null.
	m2, _ := store.Create(book.NewBook{Title: "U", Language: "vi", Chapters: []book.NewChapter{{Title: "A", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Một câu."}}}}})
	if rec := call(t, h, http.MethodGet, "/api/studio/books/"+m2.ID, ""); !strings.Contains(rec.Body.String(), `"contributors":[]`) {
		t.Fatalf("detail = %s", rec.Body)
	}
}

func TestSetExcludedEndpoint(t *testing.T) {
	h, store := studioHandler(t)
	d := uploadStory(t, h)
	target := "/api/studio/books/" + d.ID + "/chapters"
	body := func(excluded string, ids ...string) string {
		list, _ := json.Marshal(ids)
		return `{"ids":` + string(list) + excluded + `}`
	}
	a, b := d.Chapters[0].ID, d.Chapters[1].ID

	if rec := call(t, h, http.MethodPatch, target, body(`,"excluded":true`, a, b)); rec.Code != http.StatusNoContent {
		t.Fatalf("exclude = %d %s", rec.Code, rec.Body)
	}
	m, _ := store.Get(d.ID)
	if !m.Chapters[0].Excluded || !m.Chapters[1].Excluded {
		t.Fatalf("chapters = %+v", m.Chapters)
	}
	for name, bad := range map[string]string{
		"unknown id":       body(`,"excluded":false`, a, "aaaaaaaaaaaa"),
		"no ids":           body(`,"excluded":false`),
		"missing excluded": body(``, a),
		"not JSON":         `{`,
	} {
		if rec := call(t, h, http.MethodPatch, target, bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d %s, want 400", name, rec.Code, rec.Body)
		}
	}
	if m, _ = store.Get(d.ID); !m.Chapters[0].Excluded {
		t.Fatal("a refused request changed the book")
	}
	if rec := call(t, h, http.MethodPatch, "/api/studio/books/aaaaaaaaaaaa/chapters", body(`,"excluded":true`, a)); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown book = %d", rec.Code)
	}
}

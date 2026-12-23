package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/publish"
)

func getChapter(t *testing.T, h http.Handler, url string) book.OpenChapter {
	t.Helper()
	rec := call(t, h, http.MethodGet, url, "")
	var c book.OpenChapter
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("get = %d %s", rec.Code, rec.Body)
	}
	return c
}

func textBody(t *testing.T, save book.TextSave) string {
	t.Helper()
	data, err := json.Marshal(save)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSaveTextEndpoint(t *testing.T) {
	h, _ := studioHandler(t)
	d := uploadStory(t, h)
	url := "/api/studio/books/" + d.ID + "/chapters/" + d.Chapters[0].ID
	first := getChapter(t, h, url)
	if first.Version == "" || first.Title == "" || len(first.Paragraphs) == 0 {
		t.Fatalf("chapter = %+v", first)
	}

	save := book.TextSave{Base: first.Version, Title: first.Title, Paragraphs: []book.RawParagraph{{Kind: "text", Text: "Mới. Hai."}}}
	rec := call(t, h, http.MethodPut, url+"/text", textBody(t, save))
	var saved book.OpenChapter
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	if saved.Version == first.Version || len(saved.Paragraphs[0].Sentences) != 2 {
		t.Fatalf("saved = %+v", saved)
	}

	// An old base answers the present text.
	save.Paragraphs[0].Text = "Khác."
	rec = call(t, h, http.MethodPut, url+"/text", textBody(t, save))
	var conflict struct {
		Error   string           `json:"error"`
		Current book.OpenChapter `json:"current"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &conflict); err != nil || rec.Code != http.StatusConflict || conflict.Current.Version != saved.Version {
		t.Fatalf("conflict = %d %s", rec.Code, rec.Body)
	}

	for body, want := range map[string]int{
		textBody(t, book.TextSave{Base: saved.Version, Title: "T"}): http.StatusBadRequest,
		`{"bogus":1}`: http.StatusBadRequest,
	} {
		if rec := call(t, h, http.MethodPut, url+"/text", body); rec.Code != want {
			t.Fatalf("%s = %d %s", body, rec.Code, rec.Body)
		}
	}
	if rec := call(t, h, http.MethodPut, "/api/studio/books/"+d.ID+"/chapters/aaaaaaaaaaaa/text", textBody(t, save)); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown = %d", rec.Code)
	}

	// A very long chapter is more than the limit of other requests, and must still be saved.
	long := book.TextSave{Base: saved.Version, Title: saved.Title, Paragraphs: []book.RawParagraph{{Kind: "text", Text: strings.Repeat("Một câu dài. ", 120_000)}}}
	if rec := call(t, h, http.MethodPut, url+"/text", textBody(t, long)); rec.Code != http.StatusOK {
		t.Fatalf("long = %d", rec.Code)
	}
}

func TestVersionEndpoints(t *testing.T) {
	h, _ := studioHandler(t)
	d := uploadStory(t, h)
	url := "/api/studio/books/" + d.ID + "/chapters/" + d.Chapters[0].ID
	first := getChapter(t, h, url)
	if rec := call(t, h, http.MethodGet, url+"/versions", ""); rec.Code != 200 || rec.Body.String() != "[]\n" {
		t.Fatalf("versions = %d %s", rec.Code, rec.Body)
	}
	save := book.TextSave{Base: first.Version, Title: first.Title, Paragraphs: []book.RawParagraph{{Kind: "text", Text: "Mới."}}}
	if rec := call(t, h, http.MethodPut, url+"/text", textBody(t, save)); rec.Code != 200 {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	save.Paragraphs[0].Text = "Bỏ đi."
	if rec := call(t, h, http.MethodPost, url+"/versions", textBody(t, save)); rec.Code != http.StatusNoContent {
		t.Fatalf("keep = %d %s", rec.Code, rec.Body)
	}
	var list []book.VersionInfo
	rec := call(t, h, http.MethodGet, url+"/versions", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 2 {
		t.Fatalf("versions = %d %s", rec.Code, rec.Body)
	}
	old := url + "/versions/" + strconv.Itoa(list[1].N)
	rec = call(t, h, http.MethodGet, old, "")
	var v book.Version
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || rec.Code != 200 || len(v.Paragraphs) != len(first.Paragraphs) {
		t.Fatalf("version = %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, http.MethodPost, old+"/restore", `{"base":"x.y"}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"current"`) {
		t.Fatalf("stale restore = %d %s", rec.Code, rec.Body)
	}
	now := getChapter(t, h, url)
	rec = call(t, h, http.MethodPost, old+"/restore", `{"base":"`+now.Version+`"}`)
	var restored book.OpenChapter
	if err := json.Unmarshal(rec.Body.Bytes(), &restored); err != nil || rec.Code != 200 || restored.Version != first.Version {
		t.Fatalf("restore = %d %s", rec.Code, rec.Body)
	}
	for method, target := range map[string]string{
		http.MethodGet:  url + "/versions/x",
		http.MethodPost: url + "/versions/99/restore",
	} {
		if rec := call(t, h, method, target, `{"base":"x.y"}`); rec.Code != http.StatusNotFound {
			t.Fatalf("%s %s = %d", method, target, rec.Code)
		}
	}
}

// Versions stay in the Studio: a published package and an export hold only the present text.
func TestVersionsAreNeverPublishedOrExported(t *testing.T) {
	e := newE2E(t, testToken)
	url := "/api/studio/books/" + e.bookID + "/chapters/" + e.chapter[0]
	first := getChapter(t, e.studio, url)
	save := book.TextSave{Base: first.Version, Title: first.Title, Paragraphs: []book.RawParagraph{{Kind: "text", Text: "Bản mới."}}}
	if rec := call(t, e.studio, http.MethodPut, url+"/text", textBody(t, save)); rec.Code != 200 {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	if v, err := e.store.Versions(e.bookID, e.chapter[0]); err != nil || len(v) != 1 {
		t.Fatalf("versions = %v %v", v, err)
	}
	e.narrate(t)
	if j := e.publish(t, false); j.State != publish.JobDone {
		t.Fatalf("job = %+v", j)
	}
	info, err := e.lib.Get(e.bookID)
	if err != nil || len(info.Files) != 7 {
		t.Fatalf("hosting has %+v %v", info, err)
	}
	for _, f := range info.Files {
		if strings.Contains(f.Path, "history") {
			t.Errorf("published %s", f.Path)
		}
	}
	rec := call(t, e.studio, http.MethodGet, "/api/studio/books/"+e.bookID+"/export.epub", "")
	archive, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("export = %d %v", rec.Code, err)
	}
	for _, f := range archive.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(r)
		if bytes.Contains(data, []byte("Trời mưa")) {
			t.Errorf("%s holds the old text", f.Name)
		}
	}
}

func TestSplitAtEndpoints(t *testing.T) {
	h, store := studioHandler(t)
	d := uploadStory(t, h)
	url := "/api/studio/books/" + d.ID + "/chapters/" + d.Chapters[0].ID
	c := getChapter(t, h, url)
	last := len(c.Paragraphs) - 1
	body, _ := json.Marshal(book.SplitPlace{Base: c.Version, Paragraph: last, Text: c.Paragraphs[last].Text()})
	rec := call(t, h, http.MethodPost, url+"/split-at", string(body))
	var made struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &made); err != nil || rec.Code != http.StatusCreated || made.ID == "" {
		t.Fatalf("split = %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, http.MethodPost, url+"/split-at", string(body)); rec.Code != http.StatusConflict {
		t.Fatalf("split again = %d %s", rec.Code, rec.Body)
	}
	tail := "/api/studio/books/" + d.ID + "/chapters/" + made.ID
	if !getChapter(t, h, tail).UndoSplit {
		t.Fatal("undo is not offered")
	}
	if rec := call(t, h, http.MethodPost, url+"/split-at", `{"x":1}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad body = %d", rec.Code)
	}

	// Not while a job runs or a publish uploads the files.
	for _, jobs := range []studioJobs{
		{narrating: func(string) bool { return true }},
		{publishing: func(string) bool { return true }},
	} {
		mux := http.NewServeMux()
		registerStudioBooks(mux, store, jobs, nil)
		if rec := call(t, mux, http.MethodPost, tail+"/split-at/undo", ""); rec.Code != http.StatusConflict {
			t.Fatalf("busy undo = %d %s", rec.Code, rec.Body)
		}
	}
	if rec := call(t, h, http.MethodPost, tail+"/split-at/undo", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("undo = %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, http.MethodPost, tail+"/split-at/undo", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("undo again = %d", rec.Code)
	}
}

func TestSaveTextSaysWhenTheTextIsTooLarge(t *testing.T) {
	h, _ := studioHandler(t)
	d := uploadStory(t, h)
	url := "/api/studio/books/" + d.ID + "/chapters/" + d.Chapters[0].ID
	body := `{"base":"` + strings.Repeat("a", maxTextBody) + `"}`
	for _, req := range [][2]string{{http.MethodPut, "/text"}, {http.MethodPost, "/versions"}} {
		if rec := call(t, h, req[0], url+req[1], body); rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("%s = %d %s", req[1], rec.Code, rec.Body)
		}
	}
}

func TestSaveTextTakesAndRefusesFormatting(t *testing.T) {
	h, _ := studioHandler(t)
	d := uploadStory(t, h)
	url := "/api/studio/books/" + d.ID + "/chapters/" + d.Chapters[0].ID
	first := getChapter(t, h, url)
	body := `{"base":"` + first.Version + `","title":"T","readAloud":false,"formatted":true,"keep":false,"paragraphs":[` +
		`{"kind":"quote","text":"Một hai.","marks":[{"t":"b","s":0,"e":3},{"t":"br","s":3}]},{"kind":"break","text":""}]}`
	rec := call(t, h, http.MethodPut, url+"/text", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	for _, want := range []string{`"marks":[{"t":"b","s":0,"e":3},{"t":"br","s":3}]`, `{"kind":"break","sentences":[]}`, `"kind":"quote"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("answer lacks %s: %s", want, rec.Body)
		}
	}
	now := getChapter(t, h, url)
	for _, bad := range []string{`[{"t":"u","s":0,"e":1}]`, `[{"t":"b","s":0,"e":40}]`, `[{"t":"b","s":0,"e":1,"html":"<b>"}]`} {
		body := `{"base":"` + now.Version + `","title":"T","readAloud":false,"formatted":true,"paragraphs":[{"kind":"text","text":"Một.","marks":` + bad + `}]}`
		if rec := call(t, h, http.MethodPut, url+"/text", body); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d %s", bad, rec.Code, rec.Body)
		}
	}
	// A page from before formatting would save the text without it.
	old := `{"base":"` + now.Version + `","title":"T","readAloud":false,"paragraphs":[{"kind":"text","text":"Một hai."}]}`
	if rec := call(t, h, http.MethodPut, url+"/text", old); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "reload") {
		t.Fatalf("old page = %d %s", rec.Code, rec.Body)
	}
}

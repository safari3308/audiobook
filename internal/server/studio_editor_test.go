package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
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

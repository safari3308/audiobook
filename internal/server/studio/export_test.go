package studio

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/export"
)

func exportBook(t *testing.T, store *book.Store, title string) book.Manifest {
	t.Helper()
	m, err := store.Create(book.NewBook{
		Title: title, Author: "Tô Hoài", Language: "vi",
		Cover:        &book.Cover{Ext: ".png", Data: []byte("PNGDATA")},
		Contributors: []book.Contributor{{Name: "Dịch giả", Role: "trl"}},
		Credits:      "Nguồn: example.org",
		Chapters: []book.NewChapter{
			{Title: "Mục Lục", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Chương 1. Chương 2."}}},
			{Title: "Chương 1", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Tôi đi học. Trời mưa."}}},
			{Title: "Chương 2", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Hôm sau trời nắng."}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	excluded := book.LeaveOut
	if _, err := store.UpdateChapter(m.ID, m.Chapters[0].ID, nil, &excluded); err != nil {
		t.Fatal(err)
	}
	m, _ = store.Get(m.ID)
	return m
}

func TestExportDownload(t *testing.T) {
	h, store := studioHandler(t)
	m := exportBook(t, store, "Dế Mèn: phiêu lưu ký")
	rec := call(t, h, http.MethodGet, "/api/studio/books/"+m.ID+"/export.epub", "")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/epub+zip" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	cd := rec.Header().Get("Content-Disposition")
	if !strings.Contains(cd, `filename="D_-M_n-phi_u-l_u-k_.epub"`) && !strings.Contains(cd, "filename=\"") || !strings.Contains(cd, "filename*=UTF-8''D%E1%BA%BF-M%C3%A8n-phi%C3%AAu-l%C6%B0u-k%C3%BD.epub") {
		t.Fatalf("disposition = %s", cd)
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	for _, want := range []string{"mimetype", "OEBPS/content.opf", "OEBPS/credits.xhtml", "OEBPS/images/cover.png", "OEBPS/chapters/c00001.xhtml", "OEBPS/chapters/c00002.xhtml"} {
		if !names[want] {
			t.Fatalf("missing %s in %v", want, names)
		}
	}
	if names["OEBPS/chapters/c00003.xhtml"] {
		t.Fatal("the excluded index was exported by default")
	}

	rec = call(t, h, http.MethodGet, "/api/studio/books/"+m.ID+"/export.epub?includeExcluded=1", "")
	zr, _ = zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	found := false
	for _, f := range zr.File {
		found = found || f.Name == "OEBPS/chapters/c00003.xhtml"
	}
	if !found {
		t.Fatal("includeExcluded=1 should export the third Chapter")
	}
}

func TestExportDownloadErrorsAndFileNames(t *testing.T) {
	h, store := studioHandler(t)
	if rec := call(t, h, http.MethodGet, "/api/studio/books/aaaaaaaaaaaa/export.epub", ""); rec.Code != 404 {
		t.Fatalf("unknown book = %d", rec.Code)
	}
	m, _ := store.Create(book.NewBook{Title: "Chỉ mục", Language: "vi", Chapters: []book.NewChapter{
		{Title: "Mục Lục", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Một."}}},
	}})
	excluded := book.LeaveOut
	_, _ = store.UpdateChapter(m.ID, m.Chapters[0].ID, nil, &excluded)
	rec := call(t, h, http.MethodGet, "/api/studio/books/"+m.ID+"/export.epub", "")
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "no chapters") {
		t.Fatalf("nothing to export = %d %s", rec.Code, rec.Body)
	}
	if rec = call(t, h, http.MethodGet, "/api/studio/books/"+m.ID+"/export.epub?includeExcluded=true", ""); rec.Code != 200 {
		t.Fatalf("include excluded = %d", rec.Code)
	}
	for in, want := range map[string]string{"  Dế Mèn!! ": "Dế-Mèn.epub", "": "book.epub", "***": "book.epub", strings.Repeat("a", 200): strings.Repeat("a", 80) + ".epub"} {
		if got := exportFileName(in); got != want {
			t.Fatalf("exportFileName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := asciiName("Dế \"x\".epub"); got != "D_ _x_.epub" {
		t.Fatalf("asciiName = %q", got)
	}
}

func TestExportCheck(t *testing.T) {
	h, store, mgr := narrationHandler(t, &fakeTTS{}, true)
	m := exportBook(t, store, "Sách - Created with GetTextFromHtml")
	base := "/api/studio/books/" + m.ID
	get := func(q string) export.Report {
		rec := call(t, h, http.MethodGet, base+"/export/check"+q, "")
		if rec.Code != 200 {
			t.Fatalf("check = %d %s", rec.Code, rec.Body)
		}
		var r export.Report
		_ = json.Unmarshal(rec.Body.Bytes(), &r)
		return r
	}
	r := get("")
	if r.Chapters != 2 || len(r.Warnings) != 1 || r.Warnings[0].Code != export.WarnCreatedWithTitle {
		t.Fatalf("report = %+v", r)
	}
	if r = get("?includeExcluded=1"); r.Chapters != 3 {
		t.Fatalf("report = %+v", r)
	}

	// Narrate, then edit one Chapter: its audio is stale and the check says so.
	_ = call(t, h, http.MethodPut, base+"/voice", `{"voice":"Hải Đăng","speed":1}`)
	_ = call(t, h, http.MethodPost, base+"/narration", "")
	mgr.Wait()
	if err := editParagraph(store, m.ID, m.Chapters[1].ID, 0, "Trời nắng gắt."); err != nil {
		t.Fatalf("edit = %v", err)
	}
	r = get("")
	if len(r.Warnings) != 2 || r.Warnings[0] != (export.Warning{Code: export.WarnStaleAudio, Count: 1}) {
		t.Fatalf("report = %+v", r)
	}
	// A Text only Chapter is exported without audio anyway, so its old audio is no news.
	textOnly := book.TextOnly
	if _, err := store.UpdateChapter(m.ID, m.Chapters[1].ID, nil, &textOnly); err != nil {
		t.Fatal(err)
	}
	if r = get(""); r.Chapters != 2 || len(r.Warnings) != 1 {
		t.Fatalf("report = %+v", r)
	}
	if rec := call(t, h, http.MethodGet, "/api/studio/books/aaaaaaaaaaaa/export/check", ""); rec.Code != 404 {
		t.Fatalf("unknown book = %d", rec.Code)
	}
}

func TestExportAbortsWhenAChapterVanishesMidStream(t *testing.T) {
	h, store := studioHandler(t)
	m := exportBook(t, store, "Sách")
	// The manifest still lists the Chapter but its content row is gone: the stream cannot finish.
	if _, err := store.DB().Exec(`DELETE FROM chapter_contents WHERE book_id = ? AND chapter_id = ?`, m.ID, m.Chapters[2].ID); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if r := recover(); r != http.ErrAbortHandler {
			t.Fatalf("recover = %v, want http.ErrAbortHandler so the client sees a failed download", r)
		}
	}()
	rec := call(t, h, http.MethodGet, "/api/studio/books/"+m.ID+"/export.epub", "")
	t.Fatalf("handler returned normally with %d and %d bytes", rec.Code, rec.Body.Len())
}

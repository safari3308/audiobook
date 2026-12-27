package export

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/importer"
)

func para(kind, text string) book.Paragraph {
	return book.Paragraph{Kind: kind, Sentences: []book.Sentence{{ID: "x", Text: text}}}
}

type fixture struct {
	src     Source
	reads   int
	content map[string]book.ChapterContent
}

func newFixture(titles []string, excluded map[int]bool) *fixture {
	f := &fixture{content: map[string]book.ChapterContent{}}
	m := book.Manifest{ID: "0123456789ab", Title: "Dế Mèn & <Bạn>", Author: "Tô Hoài", Language: "vi"}
	for i, t := range titles {
		id := fmt.Sprintf("%012x", i+1)
		m.Chapters = append(m.Chapters, book.ChapterMeta{ID: id, Title: t, Excluded: excluded[i]})
		f.content[id] = book.ChapterContent{ID: id, Paragraphs: []book.Paragraph{
			para(book.KindHeading, t),
			para(book.KindText, fmt.Sprintf("Đây là đoạn văn của %s. Nó đủ dài để importer giữ lại làm chương & thêm <ký tự> đặc biệt.", t)),
			para(book.KindText, "Đoạn thứ hai của chương."),
		}}
	}
	f.src = Source{Manifest: m, Chapter: func(id string) (book.ChapterContent, error) {
		f.reads++
		c, ok := f.content[id]
		if !ok {
			return book.ChapterContent{}, book.ErrNotFound
		}
		return c, nil
	}}
	return f
}

func export(t *testing.T, src Source, opt Options) ([]byte, map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	if err := Write(&buf, src, opt); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		files[f.Name] = string(b)
	}
	return buf.Bytes(), files
}

func TestExportStructure(t *testing.T) {
	f := newFixture([]string{"Chương 1", "Mục Lục", "Chương 2"}, map[int]bool{1: true})
	f.src.Manifest.Contributors = []book.Contributor{{Name: "Dịch giả", Role: "trl"}}
	f.src.Manifest.Credits = "Chuyển đổi bởi A\n\nNguồn: example.org"
	f.src.Cover = func() ([]byte, string, bool, error) { return []byte("JPEG"), ".jpg", true, nil }
	raw, files := export(t, f.src, Options{Now: func() time.Time { return time.Date(2026, 12, 21, 1, 2, 3, 0, time.UTC) }})

	zr, _ := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if first := zr.File[0]; first.Name != "mimetype" || first.Method != zip.Store || files["mimetype"] != "application/epub+zip" {
		t.Fatalf("first entry = %s method %d", first.Name, first.Method)
	}
	for _, name := range []string{"META-INF/container.xml", "OEBPS/content.opf", "OEBPS/nav.xhtml", "OEBPS/style.css", "OEBPS/credits.xhtml", "OEBPS/images/cover.jpg", "OEBPS/chapters/c00001.xhtml", "OEBPS/chapters/c00002.xhtml"} {
		if _, ok := files[name]; !ok {
			t.Fatalf("missing %s", name)
		}
	}
	if _, ok := files["OEBPS/chapters/c00003.xhtml"]; ok {
		t.Fatal("the excluded Chapter must not be exported by default")
	}
	if f.reads != 2 {
		t.Fatalf("read %d Chapters, want 2", f.reads)
	}
	// Every XML file is well-formed.
	for name, body := range files {
		if strings.HasSuffix(name, ".xhtml") || strings.HasSuffix(name, ".opf") || strings.HasSuffix(name, ".xml") {
			if err := xml.NewDecoder(strings.NewReader(body)).Decode(new(struct{ XMLName xml.Name })); err != nil {
				t.Fatalf("%s is not well-formed: %v\n%s", name, err, body)
			}
		}
	}
	opf := files["OEBPS/content.opf"]
	for _, want := range []string{
		"<dc:title>Dế Mèn &amp; &lt;Bạn&gt;</dc:title>", "<dc:creator>Tô Hoài</dc:creator>", "<dc:language>vi</dc:language>",
		"<dc:contributor id=\"contrib1\">Dịch giả</dc:contributor>", "<dc:description>Chuyển đổi bởi A&#xA;&#xA;Nguồn: example.org</dc:description>", `property="role" scheme="marc:relators">trl</meta>`,
		"2026-12-21T01:02:03Z", `properties="cover-image"`, `<itemref idref="credits"/>`, "urn:audiobook:0123456789ab",
	} {
		if !strings.Contains(opf, want) {
			t.Fatalf("package file lacks %q:\n%s", want, opf)
		}
	}
	if strings.Index(opf, `idref="credits"`) > strings.Index(opf, `idref="c00001"`) {
		t.Fatal("the Credits page comes before the Chapters")
	}
	ch := files["OEBPS/chapters/c00001.xhtml"]
	if strings.Count(ch, "<h1>Chương 1</h1>") != 1 || strings.Contains(ch, "<h2>") { // the duplicate leading heading is dropped
		t.Fatalf("chapter page repeats its title:\n%s", ch)
	}
	if !strings.Contains(ch, "chương &amp; thêm &lt;ký tự&gt; đặc biệt") || !strings.Contains(ch, "<p>Đoạn thứ hai của chương.</p>") {
		t.Fatalf("chapter body = %s", ch)
	}
	if !strings.Contains(files["OEBPS/credits.xhtml"], "<p>Nguồn: example.org</p>") || !strings.Contains(files["OEBPS/credits.xhtml"], "Ghi công") {
		t.Fatalf("credits = %s", files["OEBPS/credits.xhtml"])
	}
	nav := files["OEBPS/nav.xhtml"]
	if !strings.Contains(nav, `epub:type="toc"`) || strings.Contains(nav, "Mục Lục") || !strings.Contains(nav, `href="chapters/c00002.xhtml">Chương 2<`) {
		t.Fatalf("nav = %s", nav)
	}
}

func TestExportIncludesExcludedOnRequest(t *testing.T) {
	f := newFixture([]string{"Chương 1", "Mục Lục"}, map[int]bool{1: true})
	_, files := export(t, f.src, Options{IncludeExcluded: true})
	if !strings.Contains(files["OEBPS/nav.xhtml"], "Mục Lục") || files["OEBPS/chapters/c00002.xhtml"] == "" {
		t.Fatal("the excluded Chapter should be exported when asked")
	}
	if _, ok := files["OEBPS/credits.xhtml"]; ok {
		t.Fatal("no Credits page without Credits")
	}
	if strings.Contains(files["OEBPS/content.opf"], "<dc:contributor") || strings.Contains(files["OEBPS/content.opf"], "cover-image") {
		t.Fatal("no contributors or cover were given")
	}
}

func TestNavigationIsGroupedInRangesOf100(t *testing.T) {
	titles := make([]string, 250)
	for i := range titles {
		titles[i] = fmt.Sprintf("Chương %d", i+1)
	}
	f := newFixture(titles, nil)
	_, files := export(t, f.src, Options{})
	nav := files["OEBPS/nav.xhtml"]
	for _, want := range []string{"<span>1–100</span>", "<span>101–200</span>", "<span>201–250</span>", `href="chapters/c00250.xhtml">Chương 250<`} {
		if !strings.Contains(nav, want) {
			t.Fatalf("nav lacks %q", want)
		}
	}
	if strings.Count(nav, "<span>") != 3 {
		t.Fatalf("groups = %d", strings.Count(nav, "<span>"))
	}
	if err := xml.NewDecoder(strings.NewReader(nav)).Decode(new(struct{ XMLName xml.Name })); err != nil {
		t.Fatalf("nav is not well-formed: %v", err)
	}
}

func TestExportRoundTripsThroughTheImporter(t *testing.T) {
	f := newFixture([]string{"Chương 1", "Chương 2", "Chương 3"}, nil)
	f.src.Manifest.Contributors = []book.Contributor{{Name: "Dịch giả", Role: "trl"}, {Name: "Biên tập", Role: "edt"}}
	f.src.Manifest.Credits = "Chuyển đổi bởi A <3 và B > C\nDòng hai"
	f.src.Cover = func() ([]byte, string, bool, error) { return []byte("PNG"), ".png", true, nil }
	raw, _ := export(t, f.src, Options{})
	nb, err := importer.Import("out.epub", raw)
	if err != nil {
		t.Fatal(err)
	}
	if nb.Title != f.src.Manifest.Title || nb.Author != "Tô Hoài" || nb.Language != "vi" || len(nb.Chapters) != 3 {
		t.Fatalf("imported = %q %q %q, %d chapters", nb.Title, nb.Author, nb.Language, len(nb.Chapters))
	}
	for i, c := range nb.Chapters {
		if c.Title != fmt.Sprintf("Chương %d", i+1) {
			t.Fatalf("chapter %d title = %q", i, c.Title)
		}
	}
	if got := nb.Chapters[0].Paragraphs[len(nb.Chapters[0].Paragraphs)-1].Text; got != "Đoạn thứ hai của chương." {
		t.Fatalf("last paragraph = %q", got)
	}
	if nb.Cover == nil || string(nb.Cover.Data) != "PNG" || nb.Cover.Ext != ".png" {
		t.Fatalf("cover = %+v", nb.Cover)
	}
	if nb.Credits != "Chuyển đổi bởi A <3 và B > C\nDòng hai" {
		t.Fatalf("credits = %q", nb.Credits)
	}
	if len(nb.Contributors) != 2 || nb.Contributors[0] != (book.Contributor{Name: "Dịch giả", Role: "trl"}) || nb.Contributors[1].Role != "edt" {
		t.Fatalf("contributors = %+v", nb.Contributors)
	}
}

func TestExportEscapesAndDropsControlCharacters(t *testing.T) {
	f := newFixture([]string{"A\x01B"}, nil)
	f.content[f.src.Manifest.Chapters[0].ID] = book.ChapterContent{Paragraphs: []book.Paragraph{para(book.KindText, "x\x00y \"q\" 'z' \u0007 ok")}}
	_, files := export(t, f.src, Options{})
	page := files["OEBPS/chapters/c00001.xhtml"]
	if strings.ContainsAny(page, "\x00\x01\x07") || !strings.Contains(page, "<h1>AB</h1>") || !strings.Contains(page, "xy &#34;q&#34; &#39;z&#39;  ok") {
		t.Fatalf("page = %q", page)
	}
}

func TestExportErrors(t *testing.T) {
	empty := newFixture([]string{"Mục Lục"}, map[int]bool{0: true})
	if err := Write(io.Discard, empty.src, Options{}); !errors.Is(err, ErrNothingToExport) {
		t.Fatalf("err = %v", err)
	}
	f := newFixture([]string{"A"}, nil)
	f.src.Chapter = func(string) (book.ChapterContent, error) { return book.ChapterContent{}, errors.New("disk") }
	if err := Write(io.Discard, f.src, Options{}); err == nil || !strings.Contains(err.Error(), "disk") {
		t.Fatalf("err = %v", err)
	}
	f = newFixture([]string{"A"}, nil)
	f.src.Cover = func() ([]byte, string, bool, error) { return nil, "", false, errors.New("cover gone") }
	if err := Write(io.Discard, f.src, Options{}); err == nil {
		t.Fatal("a failing cover read should fail the export")
	}
	f.src.Cover = func() ([]byte, string, bool, error) { return []byte("x"), ".bmp", true, nil }
	if _, files := export(t, f.src, Options{}); files["OEBPS/images/cover.bmp"] != "" {
		t.Fatal("an unsupported cover type is left out")
	}
}

func TestCheckWarnings(t *testing.T) {
	f := newFixture([]string{"A", "B"}, map[int]bool{1: true})
	if r := Check(f.src.Manifest, false, 0); r.Chapters != 1 || len(r.Warnings) != 0 || r.Warnings == nil {
		t.Fatalf("report = %+v", r)
	}
	if r := Check(f.src.Manifest, true, 2); r.Chapters != 2 || len(r.Warnings) != 1 || r.Warnings[0] != (Warning{Code: WarnStaleAudio, Count: 2}) {
		t.Fatalf("report = %+v", r)
	}
	f.src.Manifest.Title = "Book - Created with GetTextFromHtml"
	r := Check(f.src.Manifest, false, 1)
	if len(r.Warnings) != 2 || r.Warnings[1].Code != WarnCreatedWithTitle {
		t.Fatalf("report = %+v", r)
	}
}

func TestEmptyTitlesGetALabel(t *testing.T) {
	f := newFixture([]string{"  ", "B"}, nil)
	_, files := export(t, f.src, Options{})
	if !strings.Contains(files["OEBPS/nav.xhtml"], ">Chương 1</a>") || !strings.Contains(files["OEBPS/chapters/c00001.xhtml"], "<h1>Chương 1</h1>") {
		t.Fatalf("nav = %s", files["OEBPS/nav.xhtml"])
	}
}

func TestSelectedHasTextOnlyChapters(t *testing.T) {
	m := book.Manifest{Chapters: []book.ChapterMeta{
		{ID: "a"}, {ID: "b", Excluded: true, TextOnly: true}, {ID: "c", Excluded: true}, {ID: "d", TextOnly: true},
	}}
	for include, want := range map[bool]string{false: "abd", true: "abcd"} {
		got := ""
		for _, c := range Selected(m, include) {
			got += c.ID
		}
		if got != want {
			t.Errorf("Selected(%v) = %s, want %s", include, got, want)
		}
	}
}

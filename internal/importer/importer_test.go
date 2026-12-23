package importer

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
)

func TestImportDispatch(t *testing.T) {
	if _, err := Import("x.pdf", []byte("x")); !errors.Is(err, book.ErrInvalid) {
		t.Fatalf("pdf = %v", err)
	}
	if _, err := Import("x.docx", []byte("x")); !errors.Is(err, book.ErrInvalid) {
		t.Fatalf("docx = %v", err)
	}
	nb, err := Import("/tmp/uploads/My Story.TXT", []byte("Hello there. This is a story."))
	if err != nil {
		t.Fatal(err)
	}
	if nb.Title != "My Story" || nb.SourceFormat != "txt" || nb.SourceFileName != "My Story.TXT" || nb.Language != "en" {
		t.Fatalf("nb = %+v", nb)
	}
	if _, err := Import("empty.txt", []byte("  \n\n ")); !errors.Is(err, book.ErrInvalid) {
		t.Fatalf("empty = %v", err)
	}
}

func TestTXTChapters(t *testing.T) {
	src := "\ufeffTiêu đề\r\n\r\nLời nói đầu rất dài.\r\n\r\nChương 1: Khởi đầu\r\n\r\nTôi đi học. Trời mưa.\r\nDòng nối tiếp.\r\n\r\nĐoạn hai.\r\n\r\nChương 2\r\n\r\nHết rồi.\r\n\r\nChapter text in the middle of a line mentions Chương 3 here.\r\n"
	nb, err := importTXT([]byte(src), "de-men")
	if err != nil {
		t.Fatal(err)
	}
	if len(nb.Chapters) != 3 {
		t.Fatalf("chapters = %d: %+v", len(nb.Chapters), nb.Chapters)
	}
	if nb.Chapters[0].Title != "de-men" || nb.Chapters[1].Title != "Chương 1: Khởi đầu" || nb.Chapters[2].Title != "Chương 2" {
		t.Fatalf("titles = %q %q %q", nb.Chapters[0].Title, nb.Chapters[1].Title, nb.Chapters[2].Title)
	}
	ch1 := nb.Chapters[1].Paragraphs
	if ch1[0].Kind != book.KindHeading || ch1[1].Text != "Tôi đi học. Trời mưa. Dòng nối tiếp." || len(ch1) != 3 {
		t.Fatalf("chapter 1 paragraphs = %+v", ch1)
	}
}

func TestTXTWithoutBlankLinesUsesOneParagraphPerLine(t *testing.T) {
	nb, err := importTXT([]byte("Line one.\nLine two.\nLine three."), "t")
	if err != nil || len(nb.Chapters) != 1 || len(nb.Chapters[0].Paragraphs) != 3 {
		t.Fatalf("%+v %v", nb, err)
	}
}

func TestTXTLongChapterLikeLineIsNotAHeading(t *testing.T) {
	long := "Chapter " + strings.Repeat("very long text ", 10)
	nb, _ := importTXT([]byte("Intro.\n\n"+long+"\n\nMore."), "t")
	if len(nb.Chapters) != 1 {
		t.Fatalf("chapters = %d", len(nb.Chapters))
	}
}

func TestTXTRejectsInvalidUTF8(t *testing.T) {
	if _, err := importTXT([]byte{0xff, 0xfe, 'a'}, "t"); !errors.Is(err, book.ErrInvalid) || !strings.Contains(err.Error(), "UTF-8") {
		t.Fatalf("err = %v", err)
	}
	if _, err := importMarkdown([]byte{0xff, 0xfe, 'a'}, "t"); !errors.Is(err, book.ErrInvalid) {
		t.Fatalf("md err = %v", err)
	}
}

func TestMarkdown(t *testing.T) {
	src := "# Chương một\n\nĐây là **đoạn** đầu với [liên kết](http://x.y) và ![ảnh](a.png).\n\n## Mục nhỏ\n\n- mục một\n- mục hai\n\n> trích dẫn\n\n```\ncode here\n```\n\n---\n\n# Chương hai\n\nHết.\n"
	nb, err := importMarkdown([]byte(src), "t")
	if err != nil {
		t.Fatal(err)
	}
	if len(nb.Chapters) != 2 || nb.Chapters[0].Title != "Chương một" || nb.Chapters[1].Title != "Chương hai" {
		t.Fatalf("chapters = %+v", nb.Chapters)
	}
	var texts []string
	for _, p := range nb.Chapters[0].Paragraphs {
		texts = append(texts, p.Kind+":"+p.Text)
	}
	got := strings.Join(texts, "|")
	want := "heading:Chương một|text:Đây là đoạn đầu với liên kết và .|heading:Mục nhỏ|text:mục một|text:mục hai|quote:trích dẫn|break:"
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestMarkdownLevelTwoChaptersWhenNoLevelOne(t *testing.T) {
	nb, _ := importMarkdown([]byte("## A\n\ntext a\n\n### sub\n\nmore\n\n## B\n\ntext b"), "t")
	if len(nb.Chapters) != 2 || nb.Chapters[0].Title != "A" {
		t.Fatalf("%+v", nb.Chapters)
	}
}

func TestMarkdownWithoutHeadingsIsOneChapterAndSkipsEmptyHeading(t *testing.T) {
	nb, _ := importMarkdown([]byte("# \n\nJust text.\n"), "name")
	if len(nb.Chapters) != 1 || nb.Chapters[0].Title != "name" {
		t.Fatalf("%+v", nb.Chapters)
	}
}

func TestHTMLParagraphs(t *testing.T) {
	src := `<html><head><title>x</title><style>p{}</style></head><body>
	<h1>Chapter <i>One</i></h1>
	<p>First paragraph.<sup>12</sup> Next sentence<br/>after break.</p>
	<p>Note<a epub:type="noteref" href="#n1">1</a> text.</p>
	<aside epub:type="footnote"><p>The footnote body.</p></aside>
	<div><p>Nested</p> trailing</div>
	<script>alert(1)</script><p>  </p>
	<p>Long superscript<sup>this is long enough</sup>.</p>
	<p>On the 21<sup>st</sup> day.</p><table><tr><td>Name</td><td>Age</td></tr></table>
	</body></html>`
	paras, heading, err := htmlParagraphs(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	if heading != "Chapter One" {
		t.Fatalf("heading = %q", heading)
	}
	var got []string
	for _, p := range paras {
		got = append(got, p.Kind+":"+strings.Join(strings.Fields(p.Text), " "))
	}
	want := []string{
		"heading:Chapter One",
		"text:First paragraph. Next sentence after break.",
		"text:Note text.",
		"text:Nested",
		"text:trailing",
		"text:Long superscriptthis is long enough.",
		"text:On the 21st day.",
		"text:Name",
		"text:Age",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

// --- EPUB fixtures ---

type zipFile struct{ name, body string }

func makeZip(t *testing.T, files []zipFile) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := zw.Create(f.name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(f.body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

const containerXML = `<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`

func xhtml(body string) string {
	return `<?xml version="1.0"?><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><title>t</title></head><body>` + body + `</body></html>`
}

func epub3(t *testing.T) []byte {
	opf := `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:title>Dế Mèn phiêu lưu ký</dc:title><dc:creator>Tô Hoài</dc:creator><dc:creator>Người dịch</dc:creator></metadata>
<manifest>
<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
<item id="cov" href="images/cover.jpg" media-type="image/jpeg" properties="cover-image"/>
<item id="c0" href="text/title page.xhtml" media-type="application/xhtml+xml"/>
<item id="c1" href="text/ch1.xhtml" media-type="application/xhtml+xml"/>
<item id="c1b" href="text/ch1b.xhtml" media-type="application/xhtml+xml"/>
<item id="c2" href="text/ch2.xhtml" media-type="application/xhtml+xml"/>
<item id="img" href="images/pic.png" media-type="image/png"/>
</manifest>
<spine><itemref idref="c0"/><itemref idref="c1"/><itemref idref="c1b"/><itemref idref="c2"/><itemref idref="img"/></spine></package>`
	nav := `<html xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol>
<li><a href="text/ch1.xhtml">Chương 1: <span>Mở đầu</span></a></li>
<li><a href="text/ch2.xhtml#top">Chương 2</a></li></ol></nav></body></html>`
	return makeZip(t, []zipFile{
		{"mimetype", "application/epub+zip"},
		{"META-INF/container.xml", containerXML},
		{"OEBPS/content.opf", opf},
		{"OEBPS/nav.xhtml", nav},
		{"OEBPS/images/cover.jpg", "JPEGDATA"},
		{"OEBPS/text/title page.xhtml", xhtml("<p>Tô Hoài</p>")},
		{"OEBPS/text/ch1.xhtml", xhtml("<h1>Chương 1</h1><p>Tiệm mở cửa từ sáng sớm. Bà ngồi sau quầy.</p>")},
		{"OEBPS/text/ch1b.xhtml", xhtml("<p>Phần tiếp theo của chương một, vẫn thuộc chương một đấy.</p>")},
		{"OEBPS/text/ch2.xhtml", xhtml("<h1>Chương 2</h1><p>Hôm sau có một người khách khác. Ông rất vội.</p>")},
	})
}

func TestEPUB3(t *testing.T) {
	nb, err := Import("de-men.epub", epub3(t))
	if err != nil {
		t.Fatal(err)
	}
	if nb.Title != "Dế Mèn phiêu lưu ký" || nb.Author != "Tô Hoài, Người dịch" || nb.Language != "vi" || nb.SourceFormat != "epub" {
		t.Fatalf("metadata = %+v", nb)
	}
	if nb.Cover == nil || nb.Cover.Ext != ".jpg" || string(nb.Cover.Data) != "JPEGDATA" {
		t.Fatalf("cover = %+v", nb.Cover)
	}
	if len(nb.Chapters) != 2 {
		t.Fatalf("chapters = %d: %+v", len(nb.Chapters), nb.Chapters)
	}
	if nb.Chapters[0].Title != "Chương 1: Mở đầu" || nb.Chapters[1].Title != "Chương 2" {
		t.Fatalf("titles = %q / %q", nb.Chapters[0].Title, nb.Chapters[1].Title)
	}
	// ch1b has no TOC entry, so it joins chapter 1; the tiny title page is dropped.
	if len(nb.Chapters[0].Paragraphs) != 3 {
		t.Fatalf("chapter 1 paragraphs = %+v", nb.Chapters[0].Paragraphs)
	}
}

func TestEPUB2NCXAndMetaCover(t *testing.T) {
	opf := `<package xmlns="http://www.idpf.org/2007/opf" version="2.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">
<dc:title>Old Book</dc:title><meta name="cover" content="cv"/></metadata>
<manifest><item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/><item id="cv" href="c.png" media-type="image/png"/>
<item id="a" href="a.html" media-type="text/html"/><item id="b" href="b.html" media-type="text/html"/></manifest>
<spine toc="ncx"><itemref idref="a"/><itemref idref="b"/></spine></package>`
	ncx := `<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/"><navMap>
<navPoint id="1"><navLabel><text>First</text></navLabel><content src="a.html"/>
<navPoint id="2"><navLabel><text>Nested</text></navLabel><content src="b.html#x"/></navPoint></navPoint></navMap></ncx>`
	data := makeZip(t, []zipFile{
		{"META-INF/container.xml", strings.ReplaceAll(containerXML, "OEBPS/content.opf", "content.opf")},
		{"content.opf", opf}, {"toc.ncx", ncx}, {"c.png", "PNG"},
		{"a.html", xhtml("<p>The first chapter has some text in it, enough to count.</p>")},
		{"b.html", xhtml("<p>The second chapter has some text in it, enough to count.</p>")},
	})
	nb, err := Import("old.epub", data)
	if err != nil {
		t.Fatal(err)
	}
	if nb.Language != "en" || nb.Cover == nil || nb.Cover.Ext != ".png" {
		t.Fatalf("nb = %+v", nb)
	}
	if len(nb.Chapters) != 2 || nb.Chapters[0].Title != "First" || nb.Chapters[1].Title != "Nested" {
		t.Fatalf("chapters = %+v", nb.Chapters)
	}
}

func TestEPUBWithoutTOCUsesSpineAndHeadings(t *testing.T) {
	opf := `<package xmlns="http://www.idpf.org/2007/opf"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title></dc:title></metadata>
<manifest><item id="a" href="a.xhtml" media-type="application/xhtml+xml"/><item id="b" href="b.xhtml" media-type="application/xhtml+xml"/><item id="t" href="t.xhtml" media-type="application/xhtml+xml"/></manifest>
<spine><itemref idref="a"/><itemref idref="t"/><itemref idref="b"/><itemref idref="missing"/></spine></package>`
	data := makeZip(t, []zipFile{
		{"META-INF/container.xml", strings.ReplaceAll(containerXML, "OEBPS/content.opf", "content.opf")},
		{"content.opf", opf},
		{"a.xhtml", xhtml("<h2>Alpha</h2><p>This is a sufficiently long paragraph for alpha.</p>")},
		{"t.xhtml", xhtml("<p>tiny</p>")},
		{"b.xhtml", xhtml("<p>This chapter has no heading but plenty of text to qualify.</p>")},
	})
	nb, err := Import("untitled-book.epub", data)
	if err != nil {
		t.Fatal(err)
	}
	if nb.Title != "untitled-book" || len(nb.Chapters) != 2 || nb.Chapters[0].Title != "Alpha" || nb.Chapters[1].Title != "" {
		t.Fatalf("nb = %+v", nb)
	}
}

func TestEPUBErrors(t *testing.T) {
	cases := map[string][]byte{
		"not a zip":     []byte("hello"),
		"no container":  makeZip(t, []zipFile{{"a", "b"}}),
		"bad container": makeZip(t, []zipFile{{"META-INF/container.xml", "<container/>"}}),
		"missing opf":   makeZip(t, []zipFile{{"META-INF/container.xml", containerXML}}),
		"bad opf":       makeZip(t, []zipFile{{"META-INF/container.xml", containerXML}, {"OEBPS/content.opf", "<package"}}),
		"no text": makeZip(t, []zipFile{
			{"META-INF/container.xml", containerXML},
			{"OEBPS/content.opf", `<package xmlns="http://www.idpf.org/2007/opf"><manifest><item id="a" href="a.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="a"/></spine></package>`},
			{"OEBPS/a.xhtml", xhtml("<p>x</p>")},
		}),
	}
	for name, data := range cases {
		if _, err := Import("x.epub", data); !errors.Is(err, book.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}

func TestEPUBBlocksEscapingHrefs(t *testing.T) {
	opf := `<package xmlns="http://www.idpf.org/2007/opf"><manifest>
<item id="a" href="../../etc/passwd" media-type="application/xhtml+xml"/>
<item id="b" href="http://evil.example/x.xhtml" media-type="application/xhtml+xml"/>
<item id="c" href="ok.xhtml" media-type="application/xhtml+xml"/></manifest>
<spine><itemref idref="a"/><itemref idref="b"/><itemref idref="c"/></spine></package>`
	data := makeZip(t, []zipFile{
		{"META-INF/container.xml", strings.ReplaceAll(containerXML, "OEBPS/content.opf", "content.opf")},
		{"content.opf", opf},
		{"ok.xhtml", xhtml("<p>Only this chapter is readable, and it has enough text.</p>")},
	})
	nb, err := Import("x.epub", data)
	if err != nil || len(nb.Chapters) != 1 {
		t.Fatalf("%+v %v", nb, err)
	}
	if _, ok := resolve("a", "../../x"); ok {
		t.Fatal("must refuse to leave the archive")
	}
	if _, ok := resolve("a", "/abs"); ok {
		t.Fatal("must refuse absolute paths")
	}
	if _, ok := resolve("a", ""); ok {
		t.Fatal("must refuse empty href")
	}
	if p, ok := resolve("OEBPS", "text/ch%201.xhtml#frag"); !ok || p != "OEBPS/text/ch 1.xhtml" {
		t.Fatalf("resolve = %q %v", p, ok)
	}
}

func TestEPUBZipLimits(t *testing.T) {
	var files []zipFile
	for i := 0; i <= maxZipEntries; i++ {
		files = append(files, zipFile{fmt.Sprintf("f%d", i), ""})
	}
	if _, err := openEPUB(makeZip(t, files)); !errors.Is(err, book.ErrInvalid) {
		t.Fatalf("too many entries = %v", err)
	}

	big := strings.Repeat("a", maxEntryBytes+1)
	if _, err := openEPUB(makeZip(t, []zipFile{{"big", big}})); !errors.Is(err, book.ErrInvalid) {
		t.Fatalf("big entry = %v", err)
	}

	a, err := openEPUB(makeZip(t, []zipFile{{"x", "0123456789"}}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.read("x", 5); !errors.Is(err, book.ErrInvalid) {
		t.Fatalf("read over limit = %v", err)
	}
	if _, err := a.read("nope", 5); !errors.Is(err, book.ErrInvalid) {
		t.Fatalf("missing = %v", err)
	}
}

func TestEPUBHelpers(t *testing.T) {
	if !isHTMLMedia("TEXT/HTML") || isHTMLMedia("image/png") {
		t.Fatal("isHTMLMedia")
	}
	if !hasProperty("a nav b", "nav") || hasProperty("navigation", "nav") {
		t.Fatal("hasProperty")
	}
	if got := nonEmpty([]string{" a ", "", "  "}); len(got) != 1 || got[0] != "a" {
		t.Fatal(got)
	}
}

func TestMarkdownSetextFrontMatterAndEmphasis(t *testing.T) {
	src := "---\ntitle: x\n---\nPart One\n========\n\nSee snake_case_name and 2*3*4, *emphasis* and __bold__ <b>tag</b>.\n\nSub\n---\n\nMore text.\n"
	nb, err := importMarkdown([]byte(src), "t")
	if err != nil {
		t.Fatal(err)
	}
	if len(nb.Chapters) != 1 || nb.Chapters[0].Title != "Part One" {
		t.Fatalf("chapters = %+v", nb.Chapters)
	}
	ps := nb.Chapters[0].Paragraphs
	if ps[1].Text != "See snake_case_name and 2*3*4, emphasis and bold tag." {
		t.Fatalf("text = %q", ps[1].Text)
	}
	if ps[2].Kind != book.KindHeading || ps[2].Text != "Sub" {
		t.Fatalf("setext h2 = %+v", ps[2])
	}
}

func TestTXTHeadingRules(t *testing.T) {
	nb, _ := importTXT([]byte("Intro.\n\nPart I think we should go.\n\nChapter 3 was the hardest.\n\nChapter 4\n\nEnd."), "t")
	if len(nb.Chapters) != 2 || nb.Chapters[1].Title != "Chapter 4" {
		t.Fatalf("chapters = %+v", nb.Chapters)
	}
	nb, _ = importTXT([]byte("Chương 1\nline a\nChương 2\nline b"), "t")
	if len(nb.Chapters) != 2 {
		t.Fatalf("no-blank-line chapters = %d", len(nb.Chapters))
	}
}

func TestEPUBRepeatedSpineItemsAreReadOnce(t *testing.T) {
	var refs strings.Builder
	for i := 0; i < 50; i++ {
		refs.WriteString(`<itemref idref="a"/>`)
	}
	opf := `<package xmlns="http://www.idpf.org/2007/opf"><manifest><item id="a" href="a.xhtml" media-type="application/xhtml+xml"/></manifest><spine>` + refs.String() + `</spine></package>`
	data := makeZip(t, []zipFile{
		{"META-INF/container.xml", strings.ReplaceAll(containerXML, "OEBPS/content.opf", "content.opf")},
		{"content.opf", opf},
		{"a.xhtml", xhtml("<p>Only once, even though listed many times in the spine.</p>")},
	})
	nb, err := Import("x.epub", data)
	if err != nil || len(nb.Chapters) != 1 || len(nb.Chapters[0].Paragraphs) != 1 {
		t.Fatalf("%+v %v", nb, err)
	}
}

func TestEPUBContributorsPublisherAndDescription(t *testing.T) {
	opf := `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">
<dc:title>Sách</dc:title><dc:creator>Tác giả</dc:creator>
<dc:contributor opf:role="trl">Người dịch A</dc:contributor>
<dc:contributor id="ed">Biên tập B</dc:contributor>
<meta refines="#ed" property="role" scheme="marc:relators">edt</meta>
<dc:contributor>Người khác</dc:contributor>
<dc:publisher>Nhà xuất bản C</dc:publisher>
<dc:description>&lt;p&gt;Chuyển đổi bởi &lt;b&gt;D&lt;/b&gt; &amp;amp; nguồn: example.org&lt;/p&gt;</dc:description></metadata>
<manifest><item id="c1" href="c1.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="c1"/></spine></package>`
	data := makeZip(t, []zipFile{
		{"mimetype", "application/epub+zip"},
		{"META-INF/container.xml", containerXML},
		{"OEBPS/content.opf", opf},
		{"OEBPS/c1.xhtml", xhtml("<h1>Một</h1><p>Một đoạn văn đủ dài để được giữ lại làm chương. Thêm câu nữa cho chắc.</p>")},
	})
	nb, err := Import("a.epub", data)
	if err != nil {
		t.Fatal(err)
	}
	want := []book.Contributor{
		{Name: "Người dịch A", Role: "trl"}, {Name: "Biên tập B", Role: "edt"}, {Name: "Người khác", Role: ""},
		{Name: "Nhà xuất bản C", Role: "pbl"},
	}
	if len(nb.Contributors) != len(want) {
		t.Fatalf("contributors = %+v", nb.Contributors)
	}
	for i, w := range want {
		if nb.Contributors[i] != w {
			t.Fatalf("contributor %d = %+v, want %+v", i, nb.Contributors[i], w)
		}
	}
	if nb.Credits != "Chuyển đổi bởi D & nguồn: example.org" {
		t.Fatalf("credits = %q", nb.Credits)
	}
}

func TestEPUBKeepsAThirdPartyCreditsSection(t *testing.T) {
	opf := `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>Sách</dc:title></metadata>
<manifest><item id="c1" href="c1.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="c1"/></spine></package>`
	data := makeZip(t, []zipFile{
		{"mimetype", "application/epub+zip"},
		{"META-INF/container.xml", containerXML},
		{"OEBPS/content.opf", opf},
		{"OEBPS/c1.xhtml", xhtml(`<section epub:type="credits"><h1>Một</h1><p>Một đoạn văn đủ dài để được giữ lại làm chương. Thêm câu nữa cho chắc.</p></section>`)},
	})
	nb, err := Import("a.epub", data)
	if err != nil || len(nb.Chapters) != 1 {
		t.Fatalf("err = %v, chapters = %d: a third-party credits section is still a Chapter", err, len(nb.Chapters))
	}
}

package importer

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/text"
)

func b(s, e int) book.Mark  { return book.Mark{T: text.MarkBold, S: s, E: e} }
func it(s, e int) book.Mark { return book.Mark{T: text.MarkItalic, S: s, E: e} }
func br(s int) book.Mark    { return book.Mark{T: text.MarkBreak, S: s} }

func describe(paras []book.RawParagraph) []string {
	out := []string{}
	for _, p := range paras {
		s := p.Kind + ":" + p.Text
		for _, m := range p.Marks {
			s += fmt.Sprintf(" %s%d-%d", m.T, m.S, m.E)
		}
		out = append(out, s)
	}
	return out
}

func TestHTMLFormatting(t *testing.T) {
	src := `<html><body>
	<h1>Chương <b>một</b><br/>mở đầu</h1>
	<p><b>Đậm</b> và <strong>cũng đậm</strong>, <i>nghiêng</i> <em>nhé</em>.</p>
	<p><cite>Sách</cite> <dfn>từ</dfn> <var>x</var></p>
	<blockquote><p>Thư <i>gửi</i>.</p><blockquote><p>Lồng.</p></blockquote><h2>Đề <i>mục</i></h2>Trần</blockquote>
	<hr/>
	<p>* * *</p><p>~~~</p><p>⁂</p><p>*</p><p>—— —</p><p>. . .</p><p>**</p>
	<p>Dòng một<br/>Dòng hai</p>
	<p><i/>Không nghiêng <b class="x" />hết.</p>
	<p><u>gạch</u> <span style="font-style:italic">lớp</span> <a href="javascript:x()" onclick="y()">link</a> &lt;script&gt;</p>
	<script><b>no</b></script>
	<div><i><p>Cả đoạn.</p></i></div>
	</body></html>`
	paras, _, err := htmlParagraphs(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	for i := range paras {
		paras[i].Text, paras[i].Marks = text.CleanMarked(paras[i].Text, paras[i].Marks)
	}
	want := []string{
		"heading:Chương một mở đầu",
		"text:Đậm và cũng đậm, nghiêng nhé. b0-3 b7-15 i17-28",
		"text:Sách từ x i0-9",
		"quote:Thư gửi. i4-7",
		"quote:Lồng.",
		"heading:Đề mục",
		"quote:Trần",
		"break:", "break:", "break:", "break:", "break:", "break:",
		"text:. . .",
		"text:**",
		"text:Dòng một Dòng hai br8-0",
		"text:Không nghiêng hết.",
		"text:gạch lớp link <script>",
		"text:Cả đoạn. i0-8",
	}
	if got := describe(paras); !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%s", strings.Join(got, "\n"))
	}
}

func TestMarkdownFormatting(t *testing.T) {
	src := strings.Join([]string{
		"# Một",
		"**Đậm** __cũng__ *nghiêng* _nhé_ và ***cả hai***.",
		"",
		"*Qua",
		"hai dòng* rồi snake_case_name và 2 * 3 * 4.",
		"",
		"> Thư *gửi*",
		"> > lồng",
		"dòng lười",
		"",
		"> # Đề mục trong trích dẫn",
		"> Sau.",
		"",
		"***", "", "---", "", "___", "", "* * *", "", "• • •", "", "# # #", "",
		"Dòng một  ",
		"Dòng hai\\",
		"Dòng ba\\",
		"",
		"`**không**` và [*liên kết*](http://a_b_c) <b>thẻ</b>",
		"",
		"Trước đoạn",
		"> ngắt đoạn",
	}, "\n")
	nb, err := importMarkdown([]byte(src), "t")
	if err != nil {
		t.Fatal(err)
	}
	if len(nb.Chapters) != 1 {
		t.Fatalf("a heading in a quote started a Chapter: %+v", nb.Chapters)
	}
	want := []string{
		"heading:Một",
		"text:Đậm cũng nghiêng nhé và cả hai. b0-8 i9-20 b24-30 i24-30",
		"text:Qua hai dòng rồi snake_case_name và 2 * 3 * 4. i0-12",
		"quote:Thư gửi lồng dòng lười i4-7",
		"heading:Đề mục trong trích dẫn",
		"quote:Sau.",
		"break:", "break:", "break:", "break:", "break:", "break:",
		`text:Dòng một Dòng hai Dòng ba\ br8-0 br17-0`,
		"text:không và liên kết thẻ i9-17",
		"text:Trước đoạn",
		"quote:ngắt đoạn",
	}
	if got := describe(nb.Chapters[0].Paragraphs); !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%s", strings.Join(got, "\n"))
	}
}

func TestTXTSceneBreaks(t *testing.T) {
	src := "Chương 1\n\nMột.\n* * *\nHai.\n\n⁂\n\n. . .\n\n=====\n\nChương 2\n\n***\n\n**chữ**\n\n> không phải trích dẫn\n"
	nb, err := importTXT([]byte(src), "t")
	if err != nil {
		t.Fatal(err)
	}
	if len(nb.Chapters) != 2 {
		t.Fatalf("chapters = %+v", nb.Chapters)
	}
	if got, want := describe(nb.Chapters[0].Paragraphs), []string{"heading:Chương 1", "text:Một.", "break:", "text:Hai.", "break:", "text:. . .", "break:"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("first = %v", got)
	}
	if got, want := describe(nb.Chapters[1].Paragraphs), []string{"heading:Chương 2", "break:", "text:**chữ**", "text:> không phải trích dẫn"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("second = %v", got)
	}
	// Nothing but marks is no book.
	if nb, _ := importTXT([]byte("***\n\n---\n"), "t"); len(nb.Chapters) != 0 {
		t.Fatalf("chapters = %+v", nb.Chapters)
	}
}

// stored is what a Book made of the chapters would hold: the words and Sentences of every paragraph.
func stored(t *testing.T, chapters []book.NewChapter) []string {
	t.Helper()
	store, err := book.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := store.Create(book.NewBook{Title: "t", Language: "vi", Chapters: chapters})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range m.Chapters {
		_, content, err := store.Chapter(m.ID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range content.Paragraphs {
			if p.Kind == book.KindBreak {
				continue
			}
			line := c.Title + "/"
			for _, s := range p.Sentences {
				line += s.ID + " " + s.Text + " | "
			}
			out = append(out, line)
		}
	}
	return out
}

var words = []string{"Một", "hai.", "ba!", "tie\u0302\u0301ng", "👍", "đường", "“bốn”?", "năm[2]", "a&b", "snake_case"}

// An import with formatting gives the same words, Sentences and ids as the file without it; scene breaks made of
// marks are the only text that goes.
func TestSameWordsWithAndWithoutFormatting(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	pick := func() string { return words[r.IntN(len(words))] }
	for range 200 {
		var htmlPlain, htmlRich, mdPlain, mdRich strings.Builder
		for range 1 + r.IntN(8) {
			var plain, rich, md []string
			for range 1 + r.IntN(10) {
				w := pick()
				plain = append(plain, w)
				h, m := w, w
				switch r.IntN(8) {
				case 0:
					h, m = "<b>"+w+"</b>", "**"+w+"**"
				case 1:
					h, m = "<em>"+w+"</em>", "*"+w+"*"
				case 2:
					h, m = "<i><strong>"+w+"</strong></i>", "***"+w+"***"
				}
				rich, md = append(rich, h), append(md, m)
			}
			quote := r.IntN(4) == 0
			p := "<p>" + strings.Join(rich, " ") + "</p>"
			line := strings.Join(md, " ")
			if len(md) > 1 && r.IntN(3) == 0 {
				k := 1 + r.IntN(len(rich)-1)
				p = "<p>" + strings.Join(rich[:k], " ") + "<br/>" + strings.Join(rich[k:], " ") + "</p>"
				line = strings.Join(md[:k], " ") + "  \n" + strings.Join(md[k:], " ")
			}
			if quote {
				p = "<blockquote>" + p + "</blockquote>"
				line = "> " + strings.ReplaceAll(line, "\n", "\n> ")
			}
			htmlRich.WriteString(p)
			mdRich.WriteString(line + "\n\n")
			htmlPlain.WriteString("<p>" + strings.Join(plain, " ") + "</p>")
			mdPlain.WriteString(strings.Join(plain, " ") + "\n\n")
			if r.IntN(4) == 0 {
				htmlRich.WriteString([]string{"<hr/>", "<p>* * *</p>"}[r.IntN(2)])
				mdRich.WriteString([]string{"***\n\n", "• • •\n\n"}[r.IntN(2)])
			}
		}
		parse := func(src string) []book.NewChapter {
			paras, _, err := htmlParagraphs(strings.NewReader("<body>" + src + "</body>"))
			if err != nil {
				t.Fatal(err)
			}
			return []book.NewChapter{{Title: "c", Paragraphs: paras}}
		}
		if a, b := stored(t, parse(htmlRich.String())), stored(t, parse(htmlPlain.String())); !reflect.DeepEqual(a, b) {
			t.Fatalf("html %s\n%v\nwant\n%v", htmlRich.String(), a, b)
		}
		rich, _ := importMarkdown([]byte(mdRich.String()), "t")
		plain, _ := importMarkdown([]byte(mdPlain.String()), "t")
		if a, b := stored(t, rich.Chapters), stored(t, plain.Chapters); !reflect.DeepEqual(a, b) {
			t.Fatalf("markdown %q\n%v\nwant\n%v", mdRich.String(), a, b)
		}
	}
}

// What a link address, a picture or a tag holds is never emphasis, wherever in it the marks stand.
func TestMarkdownAddressesHoldNoEmphasis(t *testing.T) {
	var addresses []string
	for _, mark := range []string{"*", "_", "**", "__"} {
		addresses = append(addresses, "https://example.com/"+mark+"x", "https://example.com/x"+mark, "https://example.com/x/"+mark+"y/z",
			mark+"x", "x"+mark, "https://example.com/"+mark+"x"+mark)
	}
	for _, a := range addresses {
		for _, b := range addresses {
			for _, src := range []string{
				"[m](" + a + ") văn [n](" + b + ")",
				"![m](" + a + ") m văn n ![n](" + b + ")",
				`<a href="` + a + `">m</a> văn <a href="` + b + `">n</a>`,
				"<" + "a title='" + a + "'>m</a> văn <a title='" + b + "'>n</a>",
			} {
				nb, _ := importMarkdown([]byte(src), "t")
				p := nb.Chapters[0].Paragraphs[0]
				if len(p.Marks) > 0 {
					t.Fatalf("%q gave %q %v", src, p.Text, p.Marks)
				}
			}
		}
	}
	// Addresses written out keep what they hold to themselves too.
	for _, src := range []string{"https://example.com/__init__ văn", "www.example.com/_a_ và https://example.com/*b* nhé"} {
		nb, _ := importMarkdown([]byte(src), "t")
		if p := nb.Chapters[0].Paragraphs[0]; len(p.Marks) > 0 {
			t.Fatalf("%q gave %q %v", src, p.Text, p.Marks)
		}
	}
	// The marks around a link or an address still format it.
	nb, _ := importMarkdown([]byte("**[a](https://example.com/_b_)** _https://example.com/c_"), "t")
	p := nb.Chapters[0].Paragraphs[0]
	if got := describe([]book.RawParagraph{p})[0]; got != "text:a https://example.com/c b0-1 i2-23" {
		t.Fatalf("got %q", got)
	}
}

// What is nothing but scene breaks is no Chapter, a heading holds no scene break, and marks inside a word or far
// behind stay what they are.
func TestImportGuards(t *testing.T) {
	paras, _, err := htmlParagraphs(strings.NewReader("<body><h1>Một<hr/>hai</h1></body>"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paras {
		if p.Kind == book.KindBreak {
			t.Fatalf("a scene break from inside a heading: %v", describe(paras))
		}
	}

	// A document of breaks only: none starts a Chapter, also one the contents name; inside a Chapter it stays.
	long := xhtml("<p>" + strings.Repeat("Chữ viết ở đây. ", 20) + "</p>")
	breaks := xhtml("<p>* * *</p>")
	book3 := func(nav string) []byte {
		items, spine := "", ""
		for _, id := range []string{"a", "b", "c", "d"} {
			items += `<item id="` + id + `" href="` + id + `.xhtml" media-type="application/xhtml+xml"/>`
			spine += `<itemref idref="` + id + `"/>`
		}
		if nav != "" {
			items += `<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`
		}
		return makeZip(t, []zipFile{
			{"mimetype", "application/epub+zip"},
			{"META-INF/container.xml", containerXML},
			{"OEBPS/content.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>T</dc:title></metadata><manifest>` + items + `</manifest><spine>` + spine + `</spine></package>`},
			{"OEBPS/nav.xhtml", nav},
			{"OEBPS/a.xhtml", breaks},
			{"OEBPS/b.xhtml", long},
			{"OEBPS/c.xhtml", breaks},
			{"OEBPS/d.xhtml", long},
		})
	}
	contents := `<html xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="a.xhtml">A</a></li><li><a href="b.xhtml">B</a></li></ol></nav></body></html>`
	for _, tc := range []struct {
		nav   string
		kinds []string
	}{{contents, []string{"text", "break", "text"}}, {"", []string{"text", "break"}}} {
		nb, err := Import("a.epub", book3(tc.nav))
		if err != nil {
			t.Fatal(err)
		}
		var kinds []string
		for _, p := range nb.Chapters[0].Paragraphs {
			kinds = append(kinds, p.Kind)
		}
		if !reflect.DeepEqual(kinds, tc.kinds) || (tc.nav == "" && len(nb.Chapters) != 2) || (tc.nav != "" && len(nb.Chapters) != 1) {
			t.Fatalf("nav %t: %d chapters, first %v", tc.nav != "", len(nb.Chapters), kinds)
		}
	}

	md, _ := importMarkdown([]byte("# Một\n\nChữ.\n\n# \n\n***\n"), "t")
	if len(md.Chapters) != 1 {
		t.Fatalf("markdown chapters = %+v", md.Chapters)
	}
	md, _ = importMarkdown([]byte("***\n"), "t")
	if len(md.Chapters) != 0 {
		t.Fatalf("breaks alone = %+v", md.Chapters)
	}
	// Marks over a line of dashes are two scene breaks, not a heading.
	md, _ = importMarkdown([]byte("Chữ.\n\n• • •\n---\n"), "t")
	if got := describe(md.Chapters[0].Paragraphs); !reflect.DeepEqual(got, []string{"text:Chữ.", "break:", "break:"}) {
		t.Fatalf("setext = %v", got)
	}

	md, _ = importMarkdown([]byte("a__b__c và x__y__z"), "t")
	if p := md.Chapters[0].Paragraphs[0]; len(p.Marks) != 0 {
		t.Fatalf("inside a word: %q %v", p.Text, p.Marks)
	}

	// An opening mark is looked for a bounded way back.
	md, _ = importMarkdown([]byte("_xa "+strings.Repeat("*y ", maxOpenEmphasis)+"za_"), "t")
	if p := md.Chapters[0].Paragraphs[0]; len(p.Marks) != 0 {
		t.Fatalf("too far back: %q %v", p.Text, p.Marks)
	}
}

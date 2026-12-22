package export

import (
	"encoding/xml"
	"io"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/importer"
	"github.com/safari3308/audiobook/internal/text"
)

func wellFormed(t *testing.T, page string) {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(page))
	for {
		if _, err := d.Token(); err == io.EOF {
			return
		} else if err != nil {
			t.Fatalf("not well-formed: %v\n%s", err, page)
		}
	}
}

func TestExportWritesTheFormattingAndEscapesEveryText(t *testing.T) {
	f := newFixture([]string{"Một"}, nil)
	body := `<script>alert("a&b")</script> 'x' hai`
	f.content[f.src.Manifest.Chapters[0].ID] = book.ChapterContent{Paragraphs: []book.Paragraph{
		{Kind: book.KindText, Sentences: []book.Sentence{{Text: body, Marks: []book.Mark{{T: "b", S: 0, E: 8}, {T: "i", S: 4, E: 33}, {T: "br", S: 29}}}}},
		{Kind: book.KindBreak, Sentences: []book.Sentence{}},
		para(book.KindQuote, "Một."),
		para(book.KindQuote, "Hai."),
		para(book.KindText, "Ba."),
		para(book.KindQuote, "Bốn."),
	}}
	_, files := export(t, f.src, Options{})
	page := files["OEBPS/chapters/c00001.xhtml"]
	wellFormed(t, page)
	want := "<h1>Một</h1>\n" +
		"<p><strong>&lt;scr</strong><strong><em>ipt&gt;</em></strong><em>alert(&#34;a&amp;b&#34;)&lt;/script&gt;<br/>&#39;x&#39;</em> hai</p>\n" +
		"<hr/>\n<blockquote>\n<p>Một.</p>\n<p>Hai.</p>\n</blockquote>\n<p>Ba.</p>\n<blockquote>\n<p>Bốn.</p>\n</blockquote>\n"
	if !strings.Contains(page, want) {
		t.Fatalf("page = %s", page)
	}
}

// storeSource exports a Book of a store.
func storeSource(t *testing.T, s *book.Store, id string) Source {
	t.Helper()
	m, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return Source{Manifest: m, Chapter: func(cid string) (book.ChapterContent, error) {
		_, c, err := s.Chapter(id, cid)
		return c, err
	}}
}

type shaped struct {
	Kind, Text string
	Marks      []book.Mark
}

func shapes(t *testing.T, s *book.Store, id string) [][]shaped {
	t.Helper()
	m, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]shaped
	for _, c := range m.Chapters {
		if c.Kind == book.KindIntroduction {
			continue // an import adds one, and an Export leaves it out
		}
		_, content, err := s.Chapter(id, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		var chapter []shaped
		for _, p := range content.Paragraphs {
			body, marks := p.Marked()
			chapter = append(chapter, shaped{p.Kind, body, marks})
		}
		out = append(out, chapter)
	}
	return out
}

// Import, edit, save, open, export and import again keeps every format and every word.
// A scene break before the heading that repeats the title does not make the page say it twice.
func TestExportSaysTheTitleOnce(t *testing.T) {
	f := newFixture([]string{"Một"}, nil)
	f.content[f.src.Manifest.Chapters[0].ID] = book.ChapterContent{Paragraphs: []book.Paragraph{
		{Kind: book.KindBreak, Sentences: []book.Sentence{}},
		para(book.KindHeading, "Một"),
		para(book.KindText, "Hai."),
	}}
	_, files := export(t, f.src, Options{})
	if page := files["OEBPS/chapters/c00001.xhtml"]; strings.Contains(page, "<h2>") {
		t.Fatal(page)
	}
}

func TestFormattingRoundTrip(t *testing.T) {
	words := []string{"Một", "hai.", "ba!", "tiếng", "👍", "“bốn”?", "<b>", "&amp;", "\"năm\"", "a*b"}
	r := rand.New(rand.NewPCG(9, 10))
	s, err := book.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for round := range 60 {
		var paras []book.RawParagraph
		for i := range 1 + r.IntN(8) {
			kind := []string{book.KindText, book.KindText, book.KindQuote, book.KindHeading}[r.IntN(4)]
			if i > 0 && r.IntN(5) == 0 {
				paras = append(paras, book.RawParagraph{Kind: book.KindBreak})
			}
			var parts []string
			for range 1 + r.IntN(9) {
				parts = append(parts, words[r.IntN(len(words))])
			}
			body := strings.Join(parts, " ")
			n := len([]rune(body))
			var marks []book.Mark
			for range r.IntN(4) {
				from := r.IntN(n)
				marks = append(marks, book.Mark{T: []string{"b", "i"}[r.IntN(2)], S: from, E: from + 1 + r.IntN(n-from)})
			}
			for at, c := range []rune(body) {
				if c == ' ' && r.IntN(5) == 0 {
					marks = append(marks, book.Mark{T: text.MarkBreak, S: at})
				}
			}
			paras = append(paras, book.RawParagraph{Kind: kind, Text: body, Marks: marks})
		}
		m, err := s.Create(book.NewBook{Title: "T", Language: "vi", Chapters: []book.NewChapter{{Title: "Chương một", Paragraphs: append([]book.RawParagraph{{Kind: book.KindHeading, Text: "Chương một"}}, paras...)}}})
		if err != nil {
			t.Fatal(err)
		}
		// Edit: the page saves what it holds, with one more format.
		cid := m.Chapters[0].ID
		c, err := s.Open(m.ID, cid)
		if err != nil {
			t.Fatal(err)
		}
		var typed []book.RawParagraph
		for _, p := range c.Paragraphs[1:] {
			body, marks := p.Marked()
			typed = append(typed, book.RawParagraph{Kind: p.Kind, Text: body, Marks: marks})
		}
		last := &typed[len(typed)-1]
		if last.Kind != book.KindHeading {
			last.Marks = append(last.Marks, book.Mark{T: "b", S: 0, E: 1})
		}
		if _, err := s.SaveText(m.ID, cid, book.TextSave{Base: c.Version, Title: c.Title, ReadAloud: true, Formatted: true, Paragraphs: typed}); err != nil {
			t.Fatal(err)
		}
		saved := shapes(t, s, m.ID)

		raw, files := export(t, storeSource(t, s, m.ID), Options{})
		wellFormed(t, files["OEBPS/chapters/c00001.xhtml"])
		nb, err := importer.Import("out.epub", raw)
		if err != nil {
			t.Fatal(err)
		}
		again, err := s.Create(nb)
		if err != nil {
			t.Fatal(err)
		}
		if got := shapes(t, s, again.ID); !reflect.DeepEqual(got, saved) {
			t.Fatalf("round %d:\ngot  %+v\nwant %+v\n%s", round, got, saved, files["OEBPS/chapters/c00001.xhtml"])
		}
	}
}

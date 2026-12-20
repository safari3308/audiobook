package importer

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
)

// run is one piece of text at a position.
type run struct {
	x, y, size float64
	bold       bool
	s          string
}

type testPDF struct {
	title, author string
	bookmarks     []string
	pages         [][]run
	brokenPage    int // 1-based page whose content stream names a filter that does not exist
}

// bytes writes a small valid PDF using the standard Helvetica fonts.
func (p testPDF) bytes() []byte {
	var objs []string
	add := func(s string) int { objs = append(objs, s); return len(objs) }
	catalog := add("")  // 1, filled in below
	pagesObj := add("") // 2
	f1 := add("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	f2 := add("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	var kids []string
	for pi, runs := range p.pages {
		var c bytes.Buffer
		for _, r := range runs {
			font := "F1"
			if r.bold {
				font = "F2"
			}
			esc := strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`).Replace(r.s)
			fmt.Fprintf(&c, "BT /%s %g Tf %g %g Td (%s) Tj ET\n", font, r.size, r.x, r.y, esc)
		}
		filter := ""
		if p.brokenPage == pi+1 {
			filter = "/Filter /NoSuchFilter "
		}
		content := add(fmt.Sprintf("<< %s/Length %d >>\nstream\n%sendstream", filter, c.Len(), c.String()))
		page := add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 612 792] /Contents %d 0 R /Resources << /Font << /F1 %d 0 R /F2 %d 0 R >> >> >>", pagesObj, content, f1, f2))
		kids = append(kids, fmt.Sprintf("%d 0 R", page))
	}
	objs[pagesObj-1] = fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(kids), strings.Join(kids, " "))
	root := fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R", pagesObj)
	if len(p.bookmarks) > 0 {
		outlines := add("")
		var items []int
		for range p.bookmarks {
			items = append(items, add(""))
		}
		for i, t := range p.bookmarks {
			next, prev := "", ""
			if i+1 < len(items) {
				next = fmt.Sprintf(" /Next %d 0 R", items[i+1])
			}
			if i > 0 {
				prev = fmt.Sprintf(" /Prev %d 0 R", items[i-1])
			}
			objs[items[i]-1] = fmt.Sprintf("<< /Title (%s) /Parent %d 0 R%s%s >>", t, outlines, next, prev)
		}
		objs[outlines-1] = fmt.Sprintf("<< /Type /Outlines /First %d 0 R /Last %d 0 R /Count %d >>", items[0], items[len(items)-1], len(items))
		root += fmt.Sprintf(" /Outlines %d 0 R", outlines)
	}
	objs[catalog-1] = root + " >>"
	info := add(fmt.Sprintf("<< /Title (%s) /Author (%s) >>", p.title, p.author))

	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, info, xref)
	return out.Bytes()
}

// body lays out lines of 11 pt text from the top of a page, with a blank gap where a line is "".
func body(lines ...string) []run {
	var out []run
	y := 700.0
	for _, l := range lines {
		if l != "" {
			out = append(out, run{x: 72, y: y, size: 11, s: l})
		}
		y -= 14
	}
	return out
}

func texts(c book.NewChapter) []string {
	var out []string
	for _, p := range c.Paragraphs {
		out = append(out, p.Text)
	}
	return out
}

func TestPDFParagraphsAndHyphens(t *testing.T) {
	pdf := testPDF{title: "Short Tale", author: "A. Writer", pages: [][]run{body(
		"The morning was cold and the road was long and the old man",
		"walked slowly with a heavy bag. He thought of home and a ward-",
		"robe full of warm coats.",
		"",
		"The second paragraph starts after a gap. It has two sentences.",
	)}}
	nb, err := Import("tale.pdf", pdf.bytes())
	if err != nil {
		t.Fatal(err)
	}
	if nb.Title != "Short Tale" || nb.Author != "A. Writer" || nb.SourceFormat != "pdf" || nb.Language != "en" {
		t.Fatalf("meta = %+v", nb)
	}
	if len(nb.Chapters) != 1 {
		t.Fatalf("chapters = %d", len(nb.Chapters))
	}
	got := texts(nb.Chapters[0])
	if len(got) != 2 {
		t.Fatalf("paragraphs = %q", got)
	}
	if !strings.Contains(got[0], "a wardrobe full of warm coats.") || strings.Contains(got[0], "\n") {
		t.Fatalf("hyphen not joined: %q", got[0])
	}
	if got[1] != "The second paragraph starts after a gap. It has two sentences." {
		t.Fatalf("second = %q", got[1])
	}
}

// pages builds a book with a header, a page number, and chapter headings in a larger font.
func chapterBook() testPDF {
	var pages [][]run
	chapter := func(n int, title string, paras ...string) {
		for i, para := range paras {
			var runs []run
			if i == 0 {
				runs = append(runs, run{x: 72, y: 690, size: 20, bold: true, s: fmt.Sprintf("Chapter %d", n)}, run{x: 72, y: 664, size: 20, bold: true, s: title})
			}
			y := 630.0
			if i > 0 {
				y = 690
			}
			runs = append(runs, run{x: 72, y: y, size: 11, s: para + " The text goes on for a little while so that it is a real line."})
			n := len(pages) + 1
			runs = append(runs,
				run{x: 200, y: 750, size: 9, s: "THE BOOK OF TESTS"},
				run{x: 300, y: 40, size: 9, s: fmt.Sprintf("%d", n)})
			pages = append(pages, runs)
		}
	}
	chapter(1, "The Beginning", "Once there was a start.", "A second page of the first chapter.")
	chapter(2, "The Middle", "Then came the middle.", "More middle text here.")
	chapter(3, "The End", "At last it ended.", "The very last page.")
	return testPDF{title: "The Book of Tests", pages: pages}
}

func TestPDFChaptersByHeadingAndRunningTextRemoved(t *testing.T) {
	nb, err := Import("b.pdf", chapterBook().bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(nb.Chapters) != 3 {
		t.Fatalf("chapters = %d: %+v", len(nb.Chapters), nb.Chapters)
	}
	if nb.Chapters[0].Title != "Chapter 1 The Beginning" || nb.Chapters[2].Title != "Chapter 3 The End" {
		t.Fatalf("titles = %q / %q", nb.Chapters[0].Title, nb.Chapters[2].Title)
	}
	for _, c := range nb.Chapters {
		for _, p := range c.Paragraphs {
			if strings.Contains(p.Text, "BOOK OF TESTS") {
				t.Fatalf("running header kept: %q", p.Text)
			}
			if p.Text == "1" || p.Text == "2" || p.Text == "6" {
				t.Fatalf("page number kept: %q", p.Text)
			}
		}
	}
	// Each page ends a sentence, so a page break is a paragraph break.
	if n := len(nb.Chapters[0].Paragraphs); n != 3 { // heading + two pages
		t.Fatalf("chapter 1 paragraphs = %d: %q", n, texts(nb.Chapters[0]))
	}
	if nb.Chapters[0].Paragraphs[0].Kind != book.KindHeading {
		t.Fatalf("first block = %+v", nb.Chapters[0].Paragraphs[0])
	}
}

func TestPDFChaptersByBookmarks(t *testing.T) {
	// Same size everywhere: only the bookmarks say where chapters start.
	pdf := testPDF{
		bookmarks: []string{"Alpha", "Beta"},
		pages: [][]run{
			{{x: 72, y: 700, size: 11, s: "Alpha"}, {x: 72, y: 680, size: 11, s: "The first part is told here."}},
			{{x: 72, y: 700, size: 11, s: "Beta"}, {x: 72, y: 680, size: 11, s: "The second part is told here."}},
		},
	}
	nb, err := Import("m.pdf", pdf.bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(nb.Chapters) != 2 || nb.Chapters[0].Title != "Alpha" || nb.Chapters[1].Title != "Beta" {
		t.Fatalf("chapters = %+v", nb.Chapters)
	}
}

func TestPDFChapterLinesWithoutBigFonts(t *testing.T) {
	pdf := testPDF{pages: [][]run{
		{
			{x: 72, y: 700, size: 11, s: "Chapter 1"},
			{x: 72, y: 660, size: 11, s: "A short story begins right here and now."},
			{x: 72, y: 646, size: 11, s: "It has a second line that goes on."},
			{x: 72, y: 600, size: 11, s: "Chapter 2"},
			{x: 72, y: 560, size: 11, s: "The second story ends right here and now."},
			{x: 72, y: 546, size: 11, s: "It also has a second line that goes on."},
		},
	}}
	nb, err := Import("v.pdf", pdf.bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(nb.Chapters) != 2 || nb.Chapters[1].Title != "Chapter 2" {
		t.Fatalf("chapters = %+v", nb.Chapters)
	}
}

func TestPDFParagraphContinuesOnNextPage(t *testing.T) {
	pdf := testPDF{pages: [][]run{
		body("This sentence runs right to the bottom of the page and", "keeps going"),
		body("onto the next page until it finally stops here."),
	}}
	nb, err := Import("c.pdf", pdf.bytes())
	if err != nil {
		t.Fatal(err)
	}
	got := texts(nb.Chapters[0])
	if len(got) != 1 || !strings.Contains(got[0], "keeps going onto the next page") {
		t.Fatalf("paragraphs = %q", got)
	}
}

func TestPDFFootnotesDropped(t *testing.T) {
	runs := body("The main text of the page is here and it is long enough to count.")
	runs = append(runs, run{x: 72, y: 100, size: 8, s: "1 A small footnote at the bottom."})
	nb, err := Import("f.pdf", testPDF{pages: [][]run{runs}}.bytes())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range nb.Chapters[0].Paragraphs {
		if strings.Contains(p.Text, "footnote") {
			t.Fatalf("footnote kept: %q", p.Text)
		}
	}
}

func TestPDFErrors(t *testing.T) {
	cases := map[string][]byte{
		"not a pdf":  []byte("%PDF-1.4 nonsense"),
		"truncated":  chapterBook().bytes()[:200],
		"empty text": testPDF{pages: [][]run{{}}}.bytes(),
	}
	for name, data := range cases {
		if _, err := Import("x.pdf", data); !errors.Is(err, book.ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := Import("x.pdf", testPDF{pages: [][]run{{}}}.bytes()); err == nil || !strings.Contains(err.Error(), "no text layer") {
		t.Errorf("scanned message = %v", err)
	}
}

func TestPDFHelpers(t *testing.T) {
	for in, want := range map[string]bool{"12": true, "- 12 -": true, "Page 3": true, "Trang 4": true, "xiv": true, "iv.": true, "Hello": false, "": false, "3 / 40": true} {
		if got := isPageNumber(in); got != want {
			t.Errorf("isPageNumber(%q) = %v", in, got)
		}
	}
	if shape("Page 12") != shape("page  13") {
		t.Error("shape")
	}
	if joinLines("self-", "aware") != "selfaware" || joinLines("well-", "Known") != "well- Known" || joinLines("a\u00ad", "b") != "ab" || joinLines("a", "b") != "a b" {
		t.Error("joinLines")
	}
	if !endsSentence("He said “no.”") || endsSentence("and then") {
		t.Error("endsSentence")
	}
	if got := ligatures.Replace("ﬁne ﬂow"); got != "fine flow" {
		t.Error(got)
	}
}

func TestPDFSkipsBookmarkWithoutText(t *testing.T) {
	pdf := testPDF{
		bookmarks: []string{"Cover", "Alpha", "Beta"},
		pages: [][]run{
			{{x: 72, y: 700, size: 11, s: "Alpha"}, {x: 72, y: 680, size: 11, s: "The first part is told here."}},
			{{x: 72, y: 700, size: 11, s: "Beta"}, {x: 72, y: 680, size: 11, s: "The second part is told here."}},
		},
	}
	nb, err := Import("m.pdf", pdf.bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(nb.Chapters) != 2 || nb.Chapters[0].Title != "Alpha" || nb.Chapters[1].Title != "Beta" {
		t.Fatalf("chapters = %+v", nb.Chapters)
	}
}

func TestPDFShortWordsAreNotPageNumbers(t *testing.T) {
	runs := body("He asked if she would stay. She looked at the old door for a long time.", "")
	runs = append(runs, run{x: 72, y: 60, size: 11, s: "Did."}, run{x: 300, y: 40, size: 11, s: "7"})
	nb, err := Import("d.pdf", testPDF{pages: [][]run{runs}}.bytes())
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(texts(nb.Chapters[0]), " ")
	if !strings.Contains(all, "Did.") || strings.Contains(all, " 7") {
		t.Fatalf("text = %q", all)
	}
}

func TestPDFMirroredMarginsDoNotSplitParagraphs(t *testing.T) {
	left := []run{
		{x: 72, y: 700, size: 11, s: "A sentence that ends right here."},
		{x: 72, y: 686, size: 11, s: "and the next line starts a new sentence which goes on and on"},
		{x: 72, y: 672, size: 11, s: "until the paragraph ends in the end."},
	}
	right := []run{
		{x: 110, y: 700, size: 11, s: "Another page begins with some words and then stops here."},
		{x: 110, y: 686, size: 11, s: "and then it goes on across the page with more and more words"},
		{x: 110, y: 672, size: 11, s: "before it stops."},
	}
	nb, err := Import("mm.pdf", testPDF{pages: [][]run{left, right}}.bytes())
	if err != nil {
		t.Fatal(err)
	}
	// Two sentences-ending first lines are short, so only the page break and short lines may split.
	for _, p := range texts(nb.Chapters[0]) {
		if p == "and the next line starts a new sentence which goes on and on" {
			t.Fatalf("split inside a paragraph: %q", texts(nb.Chapters[0]))
		}
	}
}

func TestPDFOneDamagedPageDoesNotLoseTheBook(t *testing.T) {
	good := body("The first page is fine and has real text on it.")
	broken := testPDF{pages: [][]run{good, good}, brokenPage: 2}.bytes()
	nb, err := Import("p.pdf", broken)
	if err != nil {
		t.Fatalf("one bad page lost the book: %v", err)
	}
	if len(nb.Chapters) == 0 {
		t.Fatal("no chapters")
	}
}

func TestPDFContentLimits(t *testing.T) {
	var runs []run
	for i := 0; i < 5; i++ {
		runs = append(runs, run{x: 72, y: 700, size: 11, s: strings.Repeat("a", 900_000)})
	}
	if _, err := Import("big.pdf", testPDF{pages: [][]run{runs}}.bytes()); err == nil || !strings.Contains(err.Error(), "too much") {
		t.Fatalf("err = %v", err)
	}
}

func TestPDFTitleCleaning(t *testing.T) {
	if got := normTitle("ﬁne  Title!"); got != "fine title" {
		t.Fatal(got)
	}
	for in, want := range map[string]bool{"iv": true, "Mix": true, "xiv": true, "Did": false, "Mild": false, "Civil": false, "12": true} {
		if got := isPageNumber(in); got != want {
			t.Errorf("isPageNumber(%q) = %v", in, got)
		}
	}
}

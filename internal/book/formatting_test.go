package book

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/text"
)

func b(s, e int) Mark { return Mark{T: text.MarkBold, S: s, E: e} }
func i(s, e int) Mark { return Mark{T: text.MarkItalic, S: s, E: e} }
func br(s int) Mark   { return Mark{T: text.MarkBreak, S: s} }

// shape is everything of the paragraphs that a reader sees: kind, text and formatting.
func shape(paras []Paragraph) []RawParagraph {
	out := []RawParagraph{}
	for _, p := range paras {
		body, marks := p.Marked()
		out = append(out, RawParagraph{Kind: p.Kind, Text: body, Marks: marks})
	}
	return out
}

func ids(paras []Paragraph) []string {
	var out []string
	for _, p := range paras {
		for _, s := range p.Sentences {
			out = append(out, s.ID+" "+s.Text)
		}
	}
	return out
}

const (
	quoted = "Thư viết: “Đi đi.” Rồi thôi."
	styled = "Một câu đậm. Hai câu nghiêng! Ba dòng thơ"
)

// formattedBook has one chapter with every format.
func formattedBook(t *testing.T, s *Store) (string, string) {
	t.Helper()
	m := makeBook(t, s, NewChapter{Title: "Chương 1", Paragraphs: []RawParagraph{
		{Kind: KindHeading, Text: "Chương 1", Marks: []Mark{b(0, 8)}},
		{Kind: KindText, Text: styled, Marks: []Mark{b(4, 16), i(17, 29), br(32)}},
		{Kind: KindBreak},
		{Kind: KindQuote, Text: quoted, Marks: []Mark{i(11, 18)}},
		{Kind: KindText, Text: "Câu cuối."},
	}})
	return m.ID, m.Chapters[0].ID
}

func TestImportedFormattingIsStoredBesideTheText(t *testing.T) {
	s := newStore(t)
	id, cid := formattedBook(t, s)
	_, c, err := s.Chapter(id, cid)
	if err != nil {
		t.Fatal(err)
	}
	want := []RawParagraph{
		{Kind: KindHeading, Text: "Chương 1"}, // a heading holds plain text
		{Kind: KindText, Text: styled, Marks: []Mark{b(4, 16), i(17, 29), br(32)}},
		{Kind: KindBreak},
		{Kind: KindQuote, Text: quoted, Marks: []Mark{i(11, 18)}},
		{Kind: KindText, Text: "Câu cuối."},
	}
	if got := shape(c.Paragraphs); !reflect.DeepEqual(got, want) {
		t.Fatalf("paragraphs = %+v", got)
	}
	data, _ := os.ReadFile(filepath.Join(s.dir, id, "chapters", cid+".json"))
	// Older readers go through every paragraph's list of Sentences.
	if !strings.Contains(string(data), `"sentences": []`) || strings.Contains(string(data), "<") {
		t.Fatalf("file = %s", data)
	}
}

func TestFormattingKeepsSentencesAndChangesTheVersion(t *testing.T) {
	s := newStore(t)
	id, cid := formattedBook(t, s)
	// Sentences cut as buildParagraph would not cut them must survive a change of format.
	odd(t, s, id, cid, []Paragraph{cut(KindText, "Nửa", "câu. Và nữa."), cut(KindText, "Đuôi.")})
	before := open(t, s, id, cid)
	for name, change := range map[string]func(p *RawParagraph){
		"bold":   func(p *RawParagraph) { p.Marks = []Mark{b(0, 8)} },
		"italic": func(p *RawParagraph) { p.Marks = []Mark{i(2, 6)} },
		"break":  func(p *RawParagraph) { p.Marks = []Mark{br(3)} },
		"quote":  func(p *RawParagraph) { p.Kind = KindQuote },
		"none":   func(p *RawParagraph) { p.Kind, p.Marks = KindText, nil },
	} {
		save := editorOf(open(t, s, id, cid))
		change(&save.Paragraphs[0])
		got := mustSave(t, s, id, cid, save)
		if !reflect.DeepEqual(ids(got.Paragraphs), ids(before.Paragraphs)) {
			t.Fatalf("%s: sentences changed to %v", name, ids(got.Paragraphs))
		}
		if !reflect.DeepEqual(shape(got.Paragraphs)[0], save.Paragraphs[0]) {
			t.Fatalf("%s: saved %+v, want %+v", name, shape(got.Paragraphs)[0], save.Paragraphs[0])
		}
		if changed := got.Version != save.Base; changed != !reflect.DeepEqual(shape(open(t, s, id, cid).Paragraphs), shape(before.Paragraphs)) && name != "none" {
			t.Fatalf("%s: version changed = %v", name, changed)
		}
	}
}

func TestAChangeOfFormattingAloneIsAChange(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	save := editorOf(open(t, s, m.ID, cid))
	save.Paragraphs = []RawParagraph{{Kind: KindText, Text: "Một hai ba."}}
	mustSave(t, s, m.ID, cid, save)
	s.dropHistory(m.ID, cid)
	before := open(t, s, m.ID, cid)
	save = editorOf(before)
	save.Paragraphs[0].Marks = []Mark{b(0, 1)}
	got := mustSave(t, s, m.ID, cid, save)
	if got.Version == before.Version {
		t.Fatal("the version did not change")
	}
	// A second tab typing on the old version loses nothing: it is told of the conflict.
	other := editorOf(before)
	other.Paragraphs[0].Marks = []Mark{i(0, 1)}
	now, err := s.SaveText(m.ID, cid, other)
	if !errors.Is(err, ErrConflict) || !reflect.DeepEqual(shape(now.Paragraphs), shape(got.Paragraphs)) {
		t.Fatalf("err = %v, now = %+v", err, now)
	}
	// The text before the session, without the format, is kept as a Version, and restoring brings formats back.
	v, err := s.Version(m.ID, cid, 1)
	if err != nil || !reflect.DeepEqual(shape(v.Paragraphs), shape(before.Paragraphs)) {
		t.Fatalf("version = %+v, %v", v, err)
	}
	if _, err := s.Restore(m.ID, cid, 1, got.Version); err != nil {
		t.Fatal(err)
	}
	back, err := s.Version(m.ID, cid, 2)
	if err != nil || !reflect.DeepEqual(shape(back.Paragraphs), shape(got.Paragraphs)) {
		t.Fatalf("the formatted text is not a Version: %+v, %v", back, err)
	}
	again, err := s.Restore(m.ID, cid, 2, open(t, s, m.ID, cid).Version)
	if err != nil || !reflect.DeepEqual(shape(again.Paragraphs), shape(got.Paragraphs)) {
		t.Fatalf("restored = %+v, %v", again, err)
	}
	// "Use the other text" keeps the formatted text of the page.
	keep := editorOf(again)
	keep.Paragraphs[0].Marks = []Mark{i(0, 2)}
	if err := s.KeepVersion(m.ID, cid, keep); err != nil {
		t.Fatal(err)
	}
	list, _ := s.Versions(m.ID, cid)
	kept, _ := s.Version(m.ID, cid, list[0].N)
	if _, marks := kept.Paragraphs[0].Marked(); !slices.ContainsFunc(marks, func(m Mark) bool { return m.T == text.MarkItalic }) {
		t.Fatalf("kept = %+v", kept.Paragraphs[0])
	}
}

func TestMarksMoveWithTheCleaningOfASave(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	save := editorOf(open(t, s, m.ID, cid))
	raw := "  Tie\u0302\u0301ng[1]  👍 Vie\u0323\u0302t  "
	from := func(sub string) int { return len([]rune(raw[:strings.Index(raw, sub)])) }
	save.Paragraphs = []RawParagraph{{Kind: KindText, Text: raw, Marks: []Mark{b(from("Tie"), from("[1]")), i(from("👍"), from("👍")+1), b(from("Vie"), len([]rune(raw)))}}}
	got := mustSave(t, s, m.ID, cid, save)
	want := []RawParagraph{{Kind: KindText, Text: "Tiếng 👍 Việt", Marks: []Mark{b(0, 5), i(6, 7), b(8, 12)}}}
	if !reflect.DeepEqual(shape(got.Paragraphs)[len(got.Paragraphs)-1:], want) {
		t.Fatalf("paragraphs = %+v", shape(got.Paragraphs))
	}
}

func TestSaveRefusesMarksThatDoNotFit(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	before := files(t, s, m.ID)
	for _, p := range []RawParagraph{
		{Kind: KindText, Text: "ab", Marks: []Mark{{T: "u", S: 0, E: 1}}},
		{Kind: KindText, Text: "ab", Marks: []Mark{b(0, 3)}},
		{Kind: KindText, Text: "👍", Marks: []Mark{b(0, 2)}},
		{Kind: KindText, Text: "a b", Marks: []Mark{{T: "br", S: 1, E: 2}}},
		{Kind: KindBreak, Text: "words"},
	} {
		save := editorOf(open(t, s, m.ID, cid))
		save.Paragraphs = append(save.Paragraphs, p)
		if _, err := s.SaveText(m.ID, cid, save); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: err = %v", p, err)
		}
		if err := s.KeepVersion(m.ID, cid, save); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: keep err = %v", p, err)
		}
	}
	if !reflect.DeepEqual(files(t, s, m.ID), before) {
		t.Fatal("a refused save wrote files")
	}
}

func TestMarksThatDoNotFitAreIgnoredWhenReading(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	odd(t, s, m.ID, cid, []Paragraph{{Kind: KindText, Sentences: []Sentence{{Text: "ab", Marks: []Mark{{T: "u", S: 0, E: 1}, b(0, 9), i(0, 1)}}}}, {Kind: KindBreak}})
	c := open(t, s, m.ID, cid)
	if got := c.Paragraphs[0].Sentences[0].Marks; !reflect.DeepEqual(got, []Mark{i(0, 1)}) {
		t.Fatalf("marks = %v", got)
	}
	data, _ := json.Marshal(c.Paragraphs[1])
	if string(data) != `{"kind":"break","sentences":[]}` {
		t.Fatalf("break = %s", data)
	}
}

func TestASaveFromAPageWithoutFormattingIsRefused(t *testing.T) {
	s := newStore(t)
	id, cid := formattedBook(t, s)
	before := files(t, s, id)
	save := editorOf(open(t, s, id, cid))
	save.Formatted = false
	save.Paragraphs[0].Marks = nil
	if _, err := s.SaveText(id, cid, save); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "reload") {
		t.Fatalf("err = %v", err)
	}
	if !reflect.DeepEqual(files(t, s, id), before) {
		t.Fatal("the refused save wrote files")
	}
}

func TestSceneBreaksAloneAreNoText(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	save := editorOf(open(t, s, m.ID, cid))
	save.ReadAloud, save.Paragraphs = false, []RawParagraph{{Kind: KindBreak}}
	if _, err := s.SaveText(m.ID, cid, save); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	// An imported chapter of nothing but marks is left out, as an empty one is.
	m = makeBook(t, s, NewChapter{Title: "A", Paragraphs: []RawParagraph{{Kind: KindBreak}}}, NewChapter{Title: "B", Paragraphs: []RawParagraph{{Kind: KindText, Text: "x"}}})
	if len(m.Chapters) != 1 {
		t.Fatalf("chapters = %+v", m.Chapters)
	}
}

// Splitting at every place of a formatted paragraph and merging gives the paragraph back, and Undo the bytes.
func TestSplitAtEveryPlaceAndMerge(t *testing.T) {
	s := newStore(t)
	body := "Đậm ở đầu. Nghiêng 👍 ở giữa! Và thơ xuống dòng ở cuối đoạn này, dài hơn tám mươi ký tự."
	// A line break between two Sentences (10) and one inside a Sentence (35).
	marks := []Mark{b(0, 10), i(4, 20), br(10), br(35), i(40, 60), b(50, 85)}
	m := makeBook(t, s, NewChapter{Title: "Một", Paragraphs: []RawParagraph{
		{Kind: KindText, Text: "Mở."}, {Kind: KindBreak}, {Kind: KindQuote, Text: body, Marks: marks},
	}})
	cid := m.Chapters[0].ID
	c := open(t, s, m.ID, cid)
	want := shape(c.Paragraphs)[2]
	runes := []rune(want.Text)
	for at := 1; at < len(runes); at++ {
		c = open(t, s, m.ID, cid)
		before := files(t, s, m.ID)
		made, err := s.SplitAt(m.ID, cid, SplitPlace{Base: c.Version, Paragraph: 2, Text: want.Text, Before: string(runes[:at])})
		if err != nil {
			t.Fatalf("at %d: %v", at, err)
		}
		head, tail := open(t, s, m.ID, cid), open(t, s, m.ID, made.ID)
		noBreakAtTheEnd(t, head.Paragraphs)
		noBreakAtTheEnd(t, tail.Paragraphs)
		first, rest := shape(head.Paragraphs), shape(tail.Paragraphs)
		if len(first) != 3 || len(rest) != 1 || rest[0].Kind != KindQuote {
			t.Fatalf("at %d: head %+v tail %+v", at, first, rest)
		}
		// The two halves joined, as Backspace joins them, are the paragraph. A space at the cut goes with the
		// paragraph break, and a line break at that very space becomes it.
		space := " "
		if runes[at-1] != ' ' && runes[at] != ' ' {
			space = "" // cut inside a word
		}
		joined := first[2].Text + space + rest[0].Text
		if joined != want.Text {
			t.Fatalf("at %d: text %q", at, joined)
		}
		shift := len([]rune(first[2].Text)) + len(space)
		all := slices.Clone(first[2].Marks)
		for _, mark := range rest[0].Marks {
			mark.S += shift
			if mark.T != text.MarkBreak {
				mark.E += shift
			}
			all = append(all, mark)
		}
		if atCut := at == 10 || at == 11 || at == 35 || at == 36; !atCut && !reflect.DeepEqual(text.Normalize(joined, all), want.Marks) {
			// Cutting inside a word leaves no space, so the positions stay as they are.
			t.Fatalf("at %d: marks %v, want %v", at, text.Normalize(joined, all), want.Marks)
		}
		if err := s.UndoSplitAt(m.ID, made.ID); err != nil {
			t.Fatal(err)
		}
		if after := files(t, s, m.ID); !sameContent(before, after, cid) {
			t.Fatalf("at %d: undo did not give the chapter back", at)
		}
		// Merge keeps the formatting of both.
		c = open(t, s, m.ID, cid)
		if _, err := s.SplitAt(m.ID, cid, SplitPlace{Base: c.Version, Paragraph: 2, Text: want.Text, Before: string(runes[:at])}); err != nil {
			t.Fatal(err)
		}
		if err := s.MergeNext(m.ID, cid); err != nil {
			t.Fatal(err)
		}
		noBreakAtTheEnd(t, open(t, s, m.ID, cid).Paragraphs)
		merged := shape(open(t, s, m.ID, cid).Paragraphs)
		if !reflect.DeepEqual(merged[2:], []RawParagraph{first[2], rest[0]}) {
			t.Fatalf("at %d: merged %+v", at, merged)
		}
		save := editorOf(open(t, s, m.ID, cid))
		save.Paragraphs = append(save.Paragraphs[:2], want)
		mustSave(t, s, m.ID, cid, save)
	}
}

func sameContent(before, after map[string]string, cid string) bool {
	key := string(filepath.Separator) + filepath.Join("chapters", cid+".json")
	_, data, _ := strings.Cut(before[key], "{")
	_, now, _ := strings.Cut(after[key], "{")
	return data != "" && data == now
}

func TestSplitsNeverMakeAChapterOfSceneBreaks(t *testing.T) {
	s := newStore(t)
	m := makeBook(t, s, NewChapter{Title: "Một", Paragraphs: []RawParagraph{
		{Kind: KindBreak}, {Kind: KindText, Text: "Đầu."}, {Kind: KindBreak}, {Kind: KindText, Text: "Sau."}, {Kind: KindBreak},
	}})
	cid := m.Chapters[0].ID
	// An import drops the break before the first words; a Chapter edited by hand may start with one.
	if got := shape(open(t, s, m.ID, cid).Paragraphs); got[0].Kind == KindBreak {
		t.Fatalf("an imported Chapter starts with a break: %+v", got)
	}
	if err := s.saveChapter(m.ID, ChapterContent{ID: cid, Paragraphs: append([]Paragraph{sceneBreak()}, open(t, s, m.ID, cid).Paragraphs...)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SplitMany(m.ID, cid, []int{1}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a head of one break: %v", err)
	}
	if _, err := s.SplitMany(m.ID, cid, []int{4}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a tail of one break: %v", err)
	}
	c := open(t, s, m.ID, cid)
	if _, err := s.SplitAt(m.ID, cid, SplitPlace{Base: c.Version, Paragraph: 3, Text: "Sau.", Before: "Sau."}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a cursor before the last break: %v", err)
	}
	// The break after the cursor's paragraph closes it, so the new Chapter starts with the text after it.
	made, err := s.SplitAt(m.ID, cid, SplitPlace{Base: c.Version, Paragraph: 1, Text: "Đầu.", Before: "Đầu."})
	if err != nil {
		t.Fatal(err)
	}
	if got := shape(open(t, s, m.ID, cid).Paragraphs); len(got) != 3 || got[2].Kind != KindBreak {
		t.Fatalf("head = %+v", got)
	}
	if got := shape(open(t, s, m.ID, made.ID).Paragraphs); got[0].Text != "Sau." || got[len(got)-1].Kind != KindBreak {
		t.Fatalf("tail = %+v", got)
	}
}

func TestWhatBecomesAHeading(t *testing.T) {
	cases := []struct {
		name  string
		p     RawParagraph
		kind  string
		title string
	}{
		{"plain", RawParagraph{Kind: KindText, Text: "Chương 2"}, KindHeading, "Chương 2"},
		{"a bold line", RawParagraph{Kind: KindText, Text: "Chương 2", Marks: []Mark{b(0, 8)}}, KindHeading, "Chương 2"},
		{"one bold word", RawParagraph{Kind: KindText, Text: "Chương 2", Marks: []Mark{b(0, 6)}}, KindText, "Chương 2"},
		{"two lines", RawParagraph{Kind: KindText, Text: "Chương 2", Marks: []Mark{br(6)}}, KindText, "Chương 2"},
		{"a quote", RawParagraph{Kind: KindQuote, Text: "Chương 2"}, KindQuote, "Chương 2"},
	}
	for _, c := range cases {
		s := newStore(t)
		m := makeBook(t, s, NewChapter{Title: "Một", Paragraphs: []RawParagraph{{Kind: KindText, Text: "Đầu."}, c.p}})
		made, err := s.SplitMany(m.ID, m.Chapters[0].ID, []int{1})
		if err != nil {
			t.Fatal(err)
		}
		got := open(t, s, m.ID, made[0].ID)
		if got.Paragraphs[0].Kind != c.kind || made[0].Title != c.title {
			t.Errorf("%s: kind %s title %q", c.name, got.Paragraphs[0].Kind, made[0].Title)
		}
		if c.kind == KindHeading && len(got.Paragraphs[0].Sentences[0].Marks) != 0 {
			t.Errorf("%s: a heading kept %v", c.name, got.Paragraphs[0].Sentences[0].Marks)
		}
	}
}

func TestBulkSplitAndItsUndoKeepTheFormatting(t *testing.T) {
	s := newStore(t)
	m := makeBook(t, s, NewChapter{Title: "Chương 1", Paragraphs: []RawParagraph{
		{Kind: KindText, Text: "Đầu.", Marks: []Mark{b(0, 3)}}, {Kind: KindBreak},
		{Kind: KindText, Text: "Chương 2: Hai. Thân bài nghiêng.", Marks: []Mark{b(0, 6), i(15, 32)}}, {Kind: KindQuote, Text: "Lời."},
	}})
	cid := m.Chapters[0].ID
	before := shape(open(t, s, m.ID, cid).Paragraphs)
	cuts := []ChapterCuts{{Chapter: cid, Cuts: []Cut{{Paragraph: 2, Offset: 0, HeadingEnd: 14, Text: "Chương 2"}}}}
	if _, err := s.SplitBulk(m.ID, cuts, nil); err != nil {
		t.Fatal(err)
	}
	after, _ := s.Get(m.ID)
	tail := shape(open(t, s, m.ID, after.Chapters[1].ID).Paragraphs)
	want := []RawParagraph{{Kind: KindHeading, Text: "Chương 2: Hai."}, {Kind: KindText, Text: "Thân bài nghiêng.", Marks: []Mark{i(0, 17)}}, {Kind: KindQuote, Text: "Lời."}}
	if !reflect.DeepEqual(tail, want) {
		t.Fatalf("tail = %+v", tail)
	}
	if restored, _, err := s.UndoSplit(m.ID); err != nil || restored != 1 {
		t.Fatalf("undo = %d, %v", restored, err)
	}
	if got := shape(open(t, s, m.ID, cid).Paragraphs); !reflect.DeepEqual(got, before) {
		t.Fatalf("after undo = %+v", got)
	}
	// A format changed after the split would be lost by the undo, so the chapter is left as it is.
	if _, err := s.SplitBulk(m.ID, cuts, nil); err != nil {
		t.Fatal(err)
	}
	after, _ = s.Get(m.ID)
	save := editorOf(open(t, s, m.ID, after.Chapters[1].ID))
	save.Paragraphs[len(save.Paragraphs)-1].Marks = []Mark{b(0, 4)}
	mustSave(t, s, m.ID, after.Chapters[1].ID, save)
	if restored, skipped, err := s.UndoSplit(m.ID); err == nil || restored != 0 || skipped != 1 {
		t.Fatalf("undo over a format = %d %d %v", restored, skipped, err)
	}
}

// Hashes written before there was formatting are those of the same text today.
func TestHashesOfUnformattedTextAreUnchanged(t *testing.T) {
	c := ChapterContent{Paragraphs: []Paragraph{cut(KindHeading, "Một"), cut(KindText, "Hai câu.", "Ba.")}}
	const want = "29747c55" // computed from kind and text alone
	if got := hashText(c)[:8]; got != want {
		t.Fatalf("hash = %s", got)
	}
}

// noBreakAtTheEnd looks at the marks as they are stored: shape() puts them in the normal form first, which would
// hide a line break at the end of a paragraph.
func noBreakAtTheEnd(t *testing.T, paragraphs []Paragraph) {
	t.Helper()
	for _, p := range paragraphs {
		if len(p.Sentences) == 0 {
			continue
		}
		last := p.Sentences[len(p.Sentences)-1]
		for _, m := range last.Marks {
			if m.T == text.MarkBreak && m.S == utf8.RuneCountInString(last.Text) {
				t.Fatalf("a paragraph ends with a line break: %q %v", last.Text, last.Marks)
			}
		}
	}
}

// Every path that makes or reads a paragraph holds to one rule: it does not end with a line break.
func TestNoParagraphEndsWithALineBreak(t *testing.T) {
	sentences := []Sentence{{Text: "Một.", Marks: []Mark{br(4)}}, {Text: "Hai.", Marks: []Mark{br(4)}}}
	read := []Paragraph{{Kind: KindText, Sentences: slices.Clone(sentences)}}
	readMarks(read)
	noBreakAtTheEnd(t, read)
	if len(read[0].Sentences[0].Marks) != 1 {
		t.Fatalf("the break between two Sentences went: %+v", read[0].Sentences)
	}
	for name, p := range map[string]Paragraph{
		"split at the break": must(partOf(Paragraph{Kind: KindText, Sentences: sentences}, 0, 4)),
		"kind changed":       reformat(Paragraph{Kind: KindText, Sentences: sentences}, KindQuote, []Mark{br(4), br(9)}),
		"built":              {Sentences: markedSentences("Một. Hai.", []Mark{br(4), br(9)}, []string{"Một.", "Hai."})},
	} {
		t.Run(name, func(t *testing.T) { noBreakAtTheEnd(t, []Paragraph{p}) })
	}
}

func must(p Paragraph, ok bool) Paragraph {
	if !ok {
		panic("no paragraph")
	}
	return p
}

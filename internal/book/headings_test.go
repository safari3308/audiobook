package book

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode"
)

// defaultPattern is DEFAULT_NUMBER_PATTERN of web/src/lib/chapterGaps.ts.
const defaultPattern = `^(?:(?:Chương|Chapter)\s+(\d+)|Hồi\s+(\d+)\s*(?:[:.\-–—]\B|$))`

// story is body text long enough to keep two headings from looking like a list of titles.
var story = strings.Repeat("Trời mưa rất to và con đường vắng tanh. ", 8)

func para(s string) RawParagraph    { return RawParagraph{KindText, s, nil} }
func heading(s string) RawParagraph { return RawParagraph{KindHeading, s, nil} }

func makeBook(t *testing.T, s *Store, chapters ...NewChapter) Manifest {
	t.Helper()
	m, err := s.Create(NewBook{Title: "Sách mẫu", Language: "vi", SourceFormat: "txt", SourceFileName: "mau.txt", Chapters: chapters})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func scan(t *testing.T, s *Store, id, pattern string) ScanResult {
	t.Helper()
	res, err := s.Scan(context.Background(), id, pattern)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// ticks renders matches as "number+" when ticked and "number:reason" when not.
func ticks(res ScanResult) string {
	var out []string
	for _, c := range res.Chapters {
		for _, m := range c.Matches {
			if m.Ticked {
				out = append(out, fmt.Sprintf("%d+", m.Number))
			} else {
				out = append(out, fmt.Sprintf("%d:%s", m.Number, m.Reason))
			}
		}
	}
	return strings.Join(out, " ")
}

func tickedCuts(res ScanResult) []ChapterCuts {
	var out []ChapterCuts
	for _, c := range res.Chapters {
		cc := ChapterCuts{Chapter: c.ID}
		for _, m := range c.Matches {
			if m.Ticked {
				cc.Cuts = append(cc.Cuts, Cut{m.Paragraph, m.Offset, m.HeadingEnd, m.Text, m.Hash})
			}
		}
		if len(cc.Cuts) > 0 {
			out = append(out, cc)
		}
	}
	return out
}

func titles(t *testing.T, s *Store, id string) []string {
	t.Helper()
	m, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(m.Chapters))
	for i, c := range m.Chapters {
		out[i] = c.Title
	}
	return out
}

func numbered(n int, title string, more ...RawParagraph) NewChapter {
	return NewChapter{Title: title, Paragraphs: append([]RawParagraph{heading(title), para(story)}, more...)}
}

// contentsList is a contents page kept in one paragraph. Every third title ends a sentence, so only some of
// the entries start one.
func contentsList(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "Chương %d: Đường xa", i)
		if i%3 == 0 {
			b.WriteByte('!')
		}
		b.WriteByte(' ')
	}
	return b.String()
}

func TestScanTickRules(t *testing.T) {
	three := numbered(3, "Chương 3: Ba")
	cases := []struct {
		name     string
		chapters []NewChapter
		want     string
	}{
		{"paragraph start", []NewChapter{numbered(1, "Chương 1: Một", para("Chương 2: Hai"), para(story)), three}, "2+"},
		{"sentence start", []NewChapter{numbered(1, "Chương 1: Một", para("Hết rồi. Chương 2: Hai "+story)), three}, "2+"},
		{"sentence start in the first paragraph", []NewChapter{{Title: "Chương 1", Paragraphs: []RawParagraph{para("Chương 1: Một. Đi thôi! Chương 2: Hai " + story)}}, three}, "2+"},
		{"inside a sentence", []NewChapter{numbered(1, "Chương 1: Một", para("rồi anh ngủ Chương 2: Hai "+story)), three}, "2:inside"},
		{"glued to the text before", []NewChapter{numbered(1, "Chương 1: Một", para("rồi anh ngủChương 2: Hai "+story)), three}, "2:inside"},
		{"mention of a chapter that exists", []NewChapter{numbered(1, "Chương 1: Một", para("xem lại chương 49 nhé")), numbered(2, "Chương 2"), numbered(49, "Chương 49")}, ""},
		{"mention that does not fit", []NewChapter{numbered(1, "Chương 1: Một", para("xem lại chương 49 nhé")), three}, ""},
		{"part of another word", []NewChapter{numbered(1, "Chương 1: Một", para("tiểuchương 2 nhé")), three}, ""},
		{"number exists", []NewChapter{numbered(1, "Chương 1: Một", para("Chương 3 rất hay.")), three}, "3:exists"},
		{"contents list", []NewChapter{numbered(1, "Chương 1: Một", para("Chương 2: A"), para("Chương 3: B"), para("Chương 4: C"), para(story)), numbered(9, "Chương 9")}, "2:contents 3:contents 4:contents"},
		{"two close headings are no list", []NewChapter{numbered(1, "Chương 1: Một", para("Chương 2: A"), para("Chương 3: B"), para(story)), numbered(9, "Chương 9")}, "2+ 3+"},
		{"out of order", []NewChapter{numbered(5, "Chương 5: Năm", para("Chương 2: Hai"), para(story)), numbered(6, "Chương 6")}, "2:order"},
		{"no number", []NewChapter{numbered(1, "Chương 1: Một", para("Chương 99999999999: Lạ"), para(story)), three}, "0:order"},
		{"lowest rule wins", []NewChapter{numbered(5, "Chương 5: Năm", para("Chương 1: A"), para("Chương 2: B"), para("Chương 3: C"), para(story)), numbered(6, "Chương 6")}, "1:order 2:order 3:order"},
		{"a stray number does not block the others", []NewChapter{numbered(1, "Chương 1: Một", para("Chương 900 còn xa lắm."), para(story), para("Chương 2: Hai"), para(story), para("Chương 3: Ba"), para(story))}, "900:order 2+ 3+"},
		{"a repeated heading is ticked once", []NewChapter{numbered(1, "Chương 1: Một", para("Chương 2 kể chuyện này: "+story), para(story), para("Chương 2: Hai"), para(story)), three}, "2:text 2+"},
		{"chapters without a number share a gap", []NewChapter{numbered(1, "Chương 1: Một", para("Chương 2: Hai"), para(story)), {Title: "Ngoài lề", Paragraphs: []RawParagraph{para(story), para("Chương 3: Ba"), para(story), para("Chương 2: Hai"), para(story)}}, numbered(4, "Chương 4")}, "2+ 3+ 2:order"},
		{"last chapter is open", []NewChapter{numbered(1, "Chương 1: Một", para("Hồi 2: Hai"), para(story))}, "2+"},
		{"an age is no chapter", []NewChapter{numbered(1, "Chương 1: Một"), numbered(2, "Chương 2: Hai", para("Mẹ kể lại. Hồi 12 tuổi, bà đã phải đi làm thuê."), para("Hồi 20 tuổi tôi lấy vợ."), para("Hồi 8:30 sáng trời mưa."), para("Hồi 10-12 tuổi tôi ở quê."))}, ""},
		{"an age in a book without numbers", []NewChapter{{Title: "Thành phố", Paragraphs: []RawParagraph{para(story), para("Hồi 12 tuổi, tôi theo cha lên thành phố. " + story)}}, {Title: "Gia đình", Paragraphs: []RawParagraph{para(story), para("Hồi 20 tuổi tôi lấy vợ.")}}}, ""},
		{"hồi with punctuation or alone", []NewChapter{numbered(1, "Hồi 1: Một", para("Hồi 2. Hai"), para(story), para("Hồi 3 - Ba"), para(story), para("Hồi 4"), para(story), para("Hết rồi. Hồi 5: Năm. "+story))}, "2+ 3+ 4+ 5+"},
		{"a sentence about a chapter", []NewChapter{numbered(1, "Chương 1: Một", para("Hết rồi. Chương 2 của cuốn sách này sẽ kể tiếp."), para("Chapter 11 was filed in court. "+story))}, "2:text 11:text"},
		{"the title above the number", []NewChapter{
			{Title: "The Boy", Paragraphs: []RawParagraph{heading("The Boy"), para("Chapter 1"), para(story)}},
			{Title: "The Door", Paragraphs: []RawParagraph{heading("Part One"), heading("The Door"), heading("Chapter 2"), para(story)}},
			{Title: "The Sea", Paragraphs: []RawParagraph{heading("The Sea"), para("Chapter 3"), para(story), para("Chapter 4"), para(story)}}}, "4+"},
		{"another number below a numbered heading", []NewChapter{{Title: "Chương 1: Một", Paragraphs: []RawParagraph{heading("Chương 1: Một"), para("Chương 2: Hai"), para(story)}}, three}, "2+"},
		{"another number below the title of a chapter", []NewChapter{{Title: "Chương 1: Một", Paragraphs: []RawParagraph{heading("Khởi đầu"), para("Chương 2: Hai"), para(story)}}, three}, "2+"},
		{"a foreword that mentions chapters", []NewChapter{
			{Title: "Lời nói đầu", Paragraphs: []RawParagraph{para("Lời nói đầu"), para("Chương 2 là chương tôi thích nhất. " + story), para("Chương 1 kể về tuổi thơ. " + story)}},
			numbered(1, "Chương 1: Một"), numbered(2, "Chương 2: Hai")}, "2:exists 1:exists"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newStore(t)
			m := makeBook(t, s, c.chapters...)
			if got := ticks(scan(t, s, m.ID, defaultPattern)); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

// The case that started this: a contents chapter with every title in one paragraph, and a last chapter that
// swallowed the six after it.
func TestScanFindsChaptersInsideTheLastOne(t *testing.T) {
	s := newStore(t)
	book := []NewChapter{{Title: "Mục lục", Paragraphs: []RawParagraph{heading("Mục lục"), para(contentsList(26))}}}
	for i := 1; i <= 19; i++ {
		book = append(book, numbered(i, fmt.Sprintf("Chương %d: Đường xa", i)))
	}
	var tail []RawParagraph
	for i := 21; i <= 26; i++ {
		tail = append(tail, para(fmt.Sprintf("Chương %d: Đường xa", i)), para(story))
	}
	book = append(book, numbered(20, "Chương 20: Đường xa", tail...))
	m := makeBook(t, s, book...)

	res := scan(t, s, m.ID, defaultPattern)
	last := res.Chapters[len(res.Chapters)-1]
	if last.ID != m.Chapters[20].ID || ticks(ScanResult{Chapters: []ChapterScan{last}}) != "21+ 22+ 23+ 24+ 25+ 26+" {
		t.Fatalf("last chapter = %+v", last)
	}
	for _, c := range res.Chapters[:len(res.Chapters)-1] {
		for _, match := range c.Matches {
			if match.Ticked {
				t.Fatalf("ticked in the contents: %+v", match)
			}
		}
	}
	if n, err := s.SplitBulk(m.ID, tickedCuts(res), nil); err != nil || n != 6 {
		t.Fatalf("split = %d %v", n, err)
	}
	if got := titles(t, s, m.ID); got[26] != "Chương 26: Đường xa" || len(got) != 27 {
		t.Fatalf("titles = %q", got)
	}
	if again := scan(t, s, m.ID, defaultPattern); len(tickedCuts(again)) != 0 {
		t.Fatalf("still offered: %s", ticks(again))
	}
}

func TestScanWholeBookInOneChapter(t *testing.T) {
	s := newStore(t)
	paras := []RawParagraph{heading("Sách mẫu"), para(contentsList(4)), para("Chương 1: Đường xa"), para("Chương 3 là chương hay nhất. " + story)}
	for i := 2; i <= 4; i++ {
		paras = append(paras, para(fmt.Sprintf("Chương %d: Đường xa", i)), para(story))
	}
	m := makeBook(t, s, NewChapter{Title: "mau", Paragraphs: paras})
	res := scan(t, s, m.ID, defaultPattern)
	if res.First.ID != m.Chapters[0].ID || res.First.Heading != "" {
		t.Fatalf("first = %+v", res.First)
	}
	cuts := tickedCuts(res)
	if len(cuts) != 1 || len(cuts[0].Cuts) != 4 || cuts[0].Cuts[0].Paragraph != 2 {
		t.Fatalf("cuts = %+v (%s)", cuts, ticks(res))
	}
}

func TestScanFirstChapter(t *testing.T) {
	s := newStore(t)
	// The title carries the number of the heading that comes after the opening pages.
	m := makeBook(t, s, NewChapter{Title: "Chương 1: Một", Paragraphs: []RawParagraph{para("Nhà xuất bản Mẫu"), para("Chương 1: Một"), para(story)}}, numbered(2, "Chương 2"))
	if got := ticks(scan(t, s, m.ID, defaultPattern)); got != "1+" {
		t.Fatalf("joined opening pages: %q", got)
	}
	// A book that starts with its first heading, under the file name.
	m = makeBook(t, s, NewChapter{Title: "mau", Paragraphs: []RawParagraph{para("Chương 1: Một"), para(story), para("Chương 2: Hai"), para(story)}})
	res := scan(t, s, m.ID, defaultPattern)
	if res.First.Heading != "Chương 1: Một" || ticks(res) != "2+" {
		t.Fatalf("first = %+v, %s", res.First, ticks(res))
	}
	// Opening pages that start by mentioning a chapter are not that chapter.
	m = makeBook(t, s, NewChapter{Title: "mau", Paragraphs: []RawParagraph{para("Chương 2 là chương hay nhất. " + story), para("Chương 1: Một"), para(story), para("Chương 2: Hai"), para(story)}})
	if res := scan(t, s, m.ID, defaultPattern); res.First.Heading != "" || ticks(res) != "1+ 2+" {
		t.Fatalf("mention at the start: %+v, %s", res.First, ticks(res))
	}
	// Its own heading at the very start is never offered, also with the number in the title.
	m = makeBook(t, s, numbered(1, "Chương 1: Một"), numbered(2, "Chương 2: Hai"))
	if res := scan(t, s, m.ID, defaultPattern); len(res.Chapters) != 0 {
		t.Fatalf("complete book: %s", ticks(res))
	}
}

func TestScanPatterns(t *testing.T) {
	s := newStore(t)
	m := makeBook(t, s, NewChapter{Title: "A", Paragraphs: []RawParagraph{para("Start."), para("Chapter 5 begins"), para(story), para("Chương 6 bắt đầu")}})
	for _, p := range []string{`(?:Chương (\d+)|Chapter \d+)`, `(?:^Chương|^Chapter) (\d+)`, `chương \d+|chapter \d+`} {
		if got := ticks(scan(t, s, m.ID, p)); got != "5+ 6+" {
			t.Errorf("%s: %q", p, got)
		}
	}
	if got := scan(t, s, m.ID, "zzz"); got.Chapters == nil || len(got.Chapters) != 0 {
		t.Errorf("no match = %+v", got)
	}
	for _, bad := range []string{"", "(", "a*", strings.Repeat("a", maxPatternLen+1)} {
		if _, err := s.Scan(context.Background(), m.ID, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("Scan(%q) = %v", bad, err)
		}
	}
	if _, err := s.Scan(context.Background(), "aaaaaaaaaaaa", "x"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Scan(gone, m.ID, "x"); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	many := makeBook(t, s, NewChapter{Title: "A", Paragraphs: []RawParagraph{para(strings.Repeat("Ab. ", maxMatches+1))}})
	if _, err := s.Scan(context.Background(), many.ID, "a"); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "narrower") {
		t.Errorf("too many = %v", err)
	}
}

func TestScanProposesTheHeading(t *testing.T) {
	long := "Bên giếng Minh Khang đứng dậy " + strings.Repeat("rồi lại đi tiếp ", 8)
	cases := []struct{ source, title, body string }{
		{"Chương 2: Bên giếng", "Chương 2: Bên giếng", ""},
		{"Chương 2. Bên giếng", "Chương 2. Bên giếng", ""},
		{"Chương 2: Bên giếng. Trời sáng.", "Chương 2: Bên giếng", "Trời sáng."},
		{"Chương 2: " + long, "Chương 2", strings.TrimSpace(long)},
		{"Chương 2 - " + long, "Chương 2", strings.TrimSpace(long)},
		{"Hết rồi! Chương 2: Bên giếng. " + story, "Chương 2: Bên giếng", strings.TrimSpace(story)},
	}
	for _, c := range cases {
		s := newStore(t)
		m := makeBook(t, s, numbered(1, "Chương 1: Một", para(c.source)), numbered(3, "Chương 3"))
		res := scan(t, s, m.ID, defaultPattern)
		if got := res.Chapters[0].Matches[0]; got.Title != c.title || got.Text != "Chương 2" || !got.Ticked {
			t.Errorf("%q: match = %+v", c.source, got)
		}
		if _, err := s.SplitBulk(m.ID, tickedCuts(res), nil); err != nil {
			t.Fatal(err)
		}
		after, _ := s.Get(m.ID)
		if after.Chapters[1].Title != c.title {
			t.Errorf("%q: title = %q", c.source, after.Chapters[1].Title)
		}
		content, _ := s.ChapterContent(m.ID, after.Chapters[1].ID)
		if content.Paragraphs[0].Kind != KindHeading {
			t.Errorf("%q: opens with %+v", c.source, content.Paragraphs[0])
		}
		body := ""
		if len(content.Paragraphs) > 1 {
			body = content.Paragraphs[1].Text()
		}
		if body != c.body {
			t.Errorf("%q: body = %q", c.source, body)
		}
	}
}

func TestScanShowsTheTextAroundACut(t *testing.T) {
	s := newStore(t)
	m := makeBook(t, s, numbered(1, "Chương 1: Một", para("Đêm xuống. Chương 2: Hai. Sáng ra."), para("Chương 3: Ba"), para("Mưa.")))
	got := scan(t, s, m.ID, defaultPattern).Chapters[0].Matches
	if got[0].Before != "Đêm xuống." || got[0].After != "Sáng ra." || got[0].Offset != 11 {
		t.Errorf("inside a paragraph: %+v", got[0])
	}
	if !strings.HasSuffix(got[1].Before, "Sáng ra.") || got[1].After != "Mưa." {
		t.Errorf("whole paragraph: %+v", got[1])
	}
}

func TestSplitBulkRefusesChangedText(t *testing.T) {
	s := newStore(t)
	m := makeBook(t, s, numbered(1, "Chương 1: Một", para("Chương 2: Hai"), para(story)), numbered(3, "Chương 3", para("Chương 4: Bốn"), para(story)))
	cuts := tickedCuts(scan(t, s, m.ID, defaultPattern))
	if err := s.EditParagraph(m.ID, m.Chapters[1].ID, 2, "Khác rồi"); err != nil {
		t.Fatal(err)
	}
	before := snapshotBook(t, s, m.ID)
	if _, err := s.SplitBulk(m.ID, cuts, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed text = %v", err)
	}
	if _, err := s.SplitBulk(m.ID, []ChapterCuts{{Chapter: "aaaaaaaaaaaa", Cuts: cuts[0].Cuts}}, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("removed chapter = %v", err)
	}
	// The number is still there, but not the title the author saw.
	if err := s.EditParagraph(m.ID, m.Chapters[1].ID, 2, "Chương 4: Khác rồi"); err != nil {
		t.Fatal(err)
	}
	before = snapshotBook(t, s, m.ID)
	if _, err := s.SplitBulk(m.ID, cuts, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed title = %v", err)
	}
	c1 := m.Chapters[0].ID
	blank := " "
	for name, bad := range map[string]Cut{
		"no text":          {2, 0, 5, "", ""},
		"no heading end":   {2, 0, 0, "Chương", ""},
		"chapter start":    {0, 0, 5, "Chương", ""},
		"heading too long": {2, 0, 99, "Chương", ""},
		"heading too soon": {2, 3, 3, "ơng", ""},
		"inside a word":    {2, 0, 4, "Chương", ""},
	} {
		if _, err := s.SplitBulk(m.ID, []ChapterCuts{{Chapter: c1, Cuts: []Cut{bad}}}, nil); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s = %v", name, err)
		}
	}
	for name, gone := range map[string]Cut{"paragraph": {99, 0, 5, "Chương", ""}, "position": {2, 90, 95, "Chương", ""}} {
		if _, err := s.SplitBulk(m.ID, []ChapterCuts{{Chapter: c1, Cuts: []Cut{gone}}}, nil); !errors.Is(err, ErrConflict) {
			t.Errorf("missing %s = %v", name, err)
		}
	}
	if _, err := s.SplitBulk(m.ID, cuts[:1], &FirstChange{Title: &blank}); !errors.Is(err, ErrInvalid) {
		t.Errorf("blank title = %v", err)
	}
	second := []ChapterCuts{{Chapter: m.Chapters[1].ID, Paragraphs: []int{1}}}
	if _, err := s.SplitBulk(m.ID, second, &FirstChange{}); !errors.Is(err, ErrInvalid) {
		t.Errorf("first chapter not split = %v", err)
	}
	if after := snapshotBook(t, s, m.ID); !reflect.DeepEqual(before, after) {
		t.Fatal("a refused split changed the book")
	}
}

func TestUndoRestoresTitleAndExclude(t *testing.T) {
	yes, front, other := LeaveOut, "Phần mở đầu", "Lời tựa"
	setup := func(t *testing.T) (*Store, Manifest) {
		s := newStore(t)
		m := makeBook(t, s, NewChapter{Title: "mau", Paragraphs: []RawParagraph{para("Bìa"), para("Chương 1: Một"), para(story)}}, numbered(2, "Chương 2"))
		if _, err := s.SplitBulk(m.ID, tickedCuts(scan(t, s, m.ID, defaultPattern)), &FirstChange{Title: &front, Choice: &yes}); err != nil {
			t.Fatal(err)
		}
		got, _ := s.Get(m.ID)
		if c := got.Chapters; len(c) != 3 || c[0].Title != front || !c[0].Excluded || c[1].Title != "Chương 1: Một" || c[1].Excluded {
			t.Fatalf("after split = %+v", c)
		}
		return s, m
	}
	t.Run("untouched", func(t *testing.T) {
		s, m := setup(t)
		reopened, err := NewStore(s.dir) // undo survives a restart
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := reopened.UndoSplit(m.ID); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.Get(m.ID); !reflect.DeepEqual(got.Chapters, m.Chapters) {
			t.Fatalf("after undo = %+v", got.Chapters)
		}
	})
	t.Run("changed by the author", func(t *testing.T) {
		s, m := setup(t)
		no := Narrate
		if _, err := s.UpdateChapter(m.ID, m.Chapters[0].ID, &other, &no); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.UndoSplit(m.ID); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.Get(m.ID); got.Chapters[0].Title != other || got.Chapters[0].Excluded {
			t.Fatalf("after undo = %+v", got.Chapters[0])
		}
	})
}

// Chapters found behind opening pages that a review excluded are part of the story. What the author excluded
// by hand stays out as a whole.
func TestNewChaptersOfExcludedOnes(t *testing.T) {
	yes, no := LeaveOut, Narrate
	setup := func(t *testing.T) (*Store, string, string) {
		s := newStore(t)
		m := makeBook(t, s, NewChapter{Title: "mau", Paragraphs: []RawParagraph{para("Bìa"), para("Mục 1"), para(story), para("Mục 2"), para(story), para("Chương 1: Một"), para(story)}})
		return s, m.ID, m.Chapters[0].ID
	}
	split := func(t *testing.T, s *Store, id, pattern string, first *FirstChange) {
		t.Helper()
		if _, err := s.SplitBulk(id, tickedCuts(scan(t, s, id, pattern)), first); err != nil {
			t.Fatal(err)
		}
	}
	state := func(s *Store, id string) string {
		m, _ := s.Get(id)
		out := ""
		for _, c := range m.Chapters {
			out += map[bool]string{true: "x", false: "o"}[c.Excluded]
		}
		return out
	}
	proposed := &FirstChange{Choice: &yes, OpeningPages: true}
	t.Run("proposed", func(t *testing.T) {
		s, id, _ := setup(t)
		split(t, s, id, defaultPattern, proposed)
		before := snapshotBook(t, s, id)
		split(t, s, id, `^Mục\s+(\d+)`, proposed)
		if got := state(s, id); got != "xooo" {
			t.Fatalf("after two rounds = %s", got)
		}
		if _, _, err := s.UndoSplit(id); err != nil || !reflect.DeepEqual(before, snapshotBook(t, s, id)) {
			t.Fatalf("undo is not exact: %v", err)
		}
		// The author includes them this time; undo brings the proposal back, with what it means.
		split(t, s, id, `^Mục\s+(\d+)`, &FirstChange{Choice: &no})
		if _, _, err := s.UndoSplit(id); err != nil || !reflect.DeepEqual(before, snapshotBook(t, s, id)) {
			t.Fatalf("undo is not exact: %v", err)
		}
	})
	t.Run("proposed, then split by hand", func(t *testing.T) {
		s, id, first := setup(t)
		split(t, s, id, defaultPattern, proposed)
		if _, err := s.SplitMany(id, first, []int{3}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Split(id, first, 1, ""); err != nil {
			t.Fatal(err)
		}
		if got := state(s, id); got != "xooo" {
			t.Fatalf("chapters = %s", got)
		}
	})
	for name, exclude := range map[string]func(s *Store, id, first string) error{
		"by hand": func(s *Store, id, first string) error { return s.SetChoice(id, []string{first}, LeaveOut) },
		"by hand after a proposal": func(s *Store, id, first string) error {
			_, err := s.SplitBulk(id, tickedCuts(scan(t, s, id, defaultPattern)), proposed)
			if err == nil {
				_, err = s.UpdateChapter(id, first, nil, &no)
			}
			if err == nil {
				_, err = s.UpdateChapter(id, first, nil, &yes)
			}
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, id, first := setup(t)
			if err := exclude(s, id, first); err != nil {
				t.Fatal(err)
			}
			split(t, s, id, `^Mục\s+(\d+)`, proposed)
			if got := state(s, id); got[:3] != "xxx" {
				t.Fatalf("chapters = %s", got)
			}
		})
	}
}

// writeOldSnapshot turns the undo snapshot into one written before spec 024, which has only these two fields.
func writeOldSnapshot(t *testing.T, s *Store, id string) {
	t.Helper()
	dir, _ := s.bookDir(id)
	path := filepath.Join(dir, undoDir, undoPlan)
	var entries []struct {
		Chapter string   `json:"chapter"`
		Created []string `json:"created"`
	}
	if err := readJSON(path, &entries); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(path, entries); err != nil {
		t.Fatal(err)
	}
}

func TestUndoReadsOldSnapshots(t *testing.T) {
	s := newStore(t)
	m := bulkBook(t, s)
	c1 := m.Chapters[0].ID
	before := snapshotBook(t, s, m.ID)
	split := func() Manifest {
		t.Helper()
		if _, err := s.SplitBulk(m.ID, []ChapterCuts{{Chapter: c1, Paragraphs: []int{2, 4}}}, nil); err != nil {
			t.Fatal(err)
		}
		writeOldSnapshot(t, s, m.ID)
		after, _ := s.Get(m.ID)
		return after
	}
	split()
	if n, skipped, err := s.UndoSplit(m.ID); err != nil || n != 1 || skipped != 0 {
		t.Fatalf("undo = %d %d %v", n, skipped, err)
	}
	if !reflect.DeepEqual(before, snapshotBook(t, s, m.ID)) {
		t.Fatal("the book is not as it was")
	}
	// Interrupted before the cut chapter was shortened.
	dir, _ := s.bookDir(m.ID)
	old, _ := os.ReadFile(filepath.Join(dir, chapters, c1+".json"))
	split()
	if err := os.WriteFile(filepath.Join(dir, chapters, c1+".json"), old, filePerm); err != nil {
		t.Fatal(err)
	}
	if n, _, err := s.UndoSplit(m.ID); err != nil || n != 1 || !reflect.DeepEqual(before, snapshotBook(t, s, m.ID)) {
		t.Fatalf("undo of an interrupted split = %d %v", n, err)
	}
	// A new chapter was split again.
	after := split()
	if _, err := s.Split(m.ID, after.Chapters[1].ID, 1, ""); err != nil {
		t.Fatal(err)
	}
	words := bookWords(t, s, m.ID)
	if _, skipped, err := s.UndoSplit(m.ID); !errors.Is(err, ErrInvalid) || skipped != 1 || bookWords(t, s, m.ID) != words {
		t.Fatalf("undo after another split = %d %v", skipped, err)
	}
}

// Whatever the author does between a split and its undo, undoing neither loses nor repeats text: the words of
// the book are the same before and after it, and what nobody touched comes back.
func TestUndoAfterEditsKeepsEveryWord(t *testing.T) {
	restoredSome, skippedSome := 0, 0
	for seed := int64(0); seed < 300; seed++ {
		r := rand.New(rand.NewSource(seed))
		s := newStore(t)
		var book []NewChapter
		for i := 0; i < 3; i++ {
			var paras []RawParagraph
			for j := 0; j < 6; j++ {
				paras = append(paras, para(fmt.Sprintf("Đoạn %d của phần %d. Trời lại mưa.", j, i)))
			}
			book = append(book, NewChapter{Title: fmt.Sprint("C", i), Paragraphs: paras})
		}
		m := makeBook(t, s, book...)
		var cuts []ChapterCuts
		for _, cm := range m.Chapters {
			// The second cut lies inside a paragraph.
			cuts = append(cuts, ChapterCuts{Chapter: cm.ID, Cuts: []Cut{{Paragraph: 2, HeadingEnd: 6, Text: "Đoạn 2"}, {Paragraph: 4, Offset: 19, HeadingEnd: 23, Text: "Trời"}}})
		}
		if _, err := s.SplitBulk(m.ID, cuts, nil); err != nil {
			t.Fatal(err)
		}
		if seed%2 == 0 {
			writeOldSnapshot(t, s, m.ID)
		}
		for i := 0; i < r.Intn(4); i++ {
			now, _ := s.Get(m.ID)
			cm := now.Chapters[r.Intn(len(now.Chapters))]
			c, _ := s.ChapterContent(m.ID, cm.ID)
			n := r.Intn(len(c.Paragraphs))
			switch r.Intn(4) {
			case 0:
				_, _ = s.Split(m.ID, cm.ID, n, "")
			case 1:
				_ = s.MergeNext(m.ID, cm.ID)
			case 2:
				_ = s.DeleteParagraph(m.ID, cm.ID, n)
			case 3:
				_ = s.EditParagraph(m.ID, cm.ID, n, fmt.Sprintf("Viết lại lần %d.", i))
			}
		}
		words := bookWords(t, s, m.ID)
		restored, skipped, err := s.UndoSplit(m.ID)
		if err != nil && !errors.Is(err, ErrInvalid) || restored+skipped != 3 {
			t.Fatalf("seed %d: undo = %d %d %v", seed, restored, skipped, err)
		}
		restoredSome += restored
		skippedSome += skipped
		if got := bookWords(t, s, m.ID); got != words {
			t.Fatalf("seed %d: undo changed the text\n%q\n%q", seed, words, got)
		}
	}
	if restoredSome == 0 || skippedSome == 0 {
		t.Fatalf("restored %d, skipped %d: the test needs both", restoredSome, skippedSome)
	}
}

// snapshotBook reads everything a split may change: the chapter entries and the bytes of every chapter file.
func snapshotBook(t *testing.T, s *Store, id string) map[string]string {
	t.Helper()
	m, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	entries, _ := json.Marshal(m.Chapters)
	out := map[string]string{"entries": string(entries)}
	dir, _ := s.bookDir(id)
	files, _ := filepath.Glob(filepath.Join(dir, chapters, "*"))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(f)] = string(data)
	}
	return out
}

func squeeze(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

func bookWords(t *testing.T, s *Store, id string) string {
	t.Helper()
	m, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	var parts []string
	for _, cm := range m.Chapters {
		c, err := s.ChapterContent(id, cm.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Paragraphs) == 0 {
			t.Fatalf("chapter %q is empty", cm.Title)
		}
		for _, p := range c.Paragraphs {
			if p.Text() == "" {
				t.Fatalf("empty paragraph in %q", cm.Title)
			}
			parts = append(parts, p.Text())
		}
	}
	return strings.Join(parts, " ")
}

// Random books, random cuts at word borders anywhere in any paragraph and random heading ends: the words of
// the book stay the same, in order, and undo brings back every byte.
func TestSplitLosesNoTextAndUndoIsExact(t *testing.T) {
	words := []string{"Chương", "5:", "Hồi", "đứng", "dậy.", "Tắm", "thuốc", "“Đi", "đâu?”", "—", "ngủ…", "3.14", "Mr.", "Smith", "[1", "2]", "nghiêng", "ngả!", "Ừ.", "ẩm\u3000thấp", "😀", "(và", "rồi)", "Chapter", "12", "Quỳnh", "Ở", "TP.", "Huế;"}
	for seed := int64(0); seed < 150; seed++ {
		r := rand.New(rand.NewSource(seed))
		sentence := func(n int) string {
			var b []string
			for i := 0; i < n; i++ {
				b = append(b, words[r.Intn(len(words))])
			}
			return strings.Join(b, " ")
		}
		s := newStore(t)
		var book []NewChapter
		for i := 0; i < 1+r.Intn(3); i++ {
			var paras []RawParagraph
			for j := 0; j < 1+r.Intn(5); j++ {
				kind := KindText
				if r.Intn(4) == 0 {
					kind = KindHeading
				}
				paras = append(paras, RawParagraph{Kind: kind, Text: sentence(2 + r.Intn(40))})
			}
			book = append(book, NewChapter{Title: fmt.Sprint("C", i), Paragraphs: paras})
		}
		m := makeBook(t, s, book...)
		before, wordsBefore := snapshotBook(t, s, m.ID), bookWords(t, s, m.ID)

		var cuts []ChapterCuts
		for _, cm := range m.Chapters {
			c, _ := s.ChapterContent(m.ID, cm.ID)
			cc := ChapterCuts{Chapter: cm.ID}
			for pi, p := range c.Paragraphs {
				runes := []rune(p.Text())
				var starts []int
				for i := range runes {
					if runes[i] != ' ' && (i == 0 || runes[i-1] == ' ') && (pi > 0 || i > 0) {
						starts = append(starts, i)
					}
				}
				for _, at := range starts {
					if r.Intn(12) > 0 {
						continue
					}
					ends := []int{len(runes)}
					for i := at + 1; i < len(runes); i++ {
						if runes[i] == ' ' {
							ends = append(ends, i)
						}
					}
					end := at + 1
					for end < len(runes) && runes[end] != ' ' {
						end++
					}
					cc.Cuts = append(cc.Cuts, Cut{pi, at, ends[r.Intn(len(ends))], string(runes[at:end]), ""})
				}
			}
			if len(cc.Cuts) > 0 {
				r.Shuffle(len(cc.Cuts), func(i, j int) { cc.Cuts[i], cc.Cuts[j] = cc.Cuts[j], cc.Cuts[i] })
				cuts = append(cuts, cc)
			}
		}
		if len(cuts) == 0 {
			continue
		}
		var first *FirstChange
		if cuts[0].Chapter == m.Chapters[0].ID && r.Intn(2) == 0 {
			title, excluded := "Phần mở đầu", LeaveOut
			first = &FirstChange{Title: &title, Choice: &excluded}
		}
		created, err := s.SplitBulk(m.ID, cuts, first)
		if err != nil {
			t.Fatalf("seed %d: %v (%+v)", seed, err, cuts)
		}
		want := 0
		for _, c := range cuts {
			want += len(c.Cuts)
		}
		// Joined with single spaces the text is the same, character by character.
		if got := bookWords(t, s, m.ID); got != wordsBefore || created != want {
			t.Fatalf("seed %d: created %d of %d\n%q\n%q", seed, created, want, wordsBefore, got)
		}
		if _, skipped, err := s.UndoSplit(m.ID); err != nil || skipped != 0 {
			t.Fatalf("seed %d: undo %d %v", seed, skipped, err)
		}
		if !reflect.DeepEqual(before, snapshotBook(t, s, m.ID)) {
			t.Fatalf("seed %d: undo is not exact", seed)
		}
	}
}

// The same through the search, with headings glued to the text around them.
func TestSplitAtFoundHeadingsLosesNoText(t *testing.T) {
	joins := []string{" ", ". ", "", "! ", " “", "… "}
	for seed := int64(0); seed < 80; seed++ {
		r := rand.New(rand.NewSource(seed))
		var paras []RawParagraph
		n := 2
		for i := 0; i < 6; i++ {
			raw := "Mưa đêm rơi xuống phố nhỏ"
			for j := 0; j < 1+r.Intn(3); j++ {
				raw += joins[r.Intn(len(joins))] + fmt.Sprintf("Chương %d: Đường về", n) + joins[r.Intn(len(joins))] + story
				n++
			}
			kind := KindText
			if r.Intn(5) == 0 {
				kind = KindHeading
			}
			paras = append(paras, RawParagraph{kind, raw, nil})
		}
		s := newStore(t)
		m := makeBook(t, s, NewChapter{Title: "Chương 1", Paragraphs: paras})
		before, wordsBefore := snapshotBook(t, s, m.ID), bookWords(t, s, m.ID)
		cc := ChapterCuts{Chapter: m.Chapters[0].ID}
		for _, match := range scan(t, s, m.ID, defaultPattern).Chapters[0].Matches { // ticked or not
			cc.Cuts = append(cc.Cuts, Cut{match.Paragraph, match.Offset, match.HeadingEnd, match.Text, match.Hash})
		}
		if len(cc.Cuts) != n-2 {
			t.Fatalf("seed %d: found %d of %d", seed, len(cc.Cuts), n-2)
		}
		if _, err := s.SplitBulk(m.ID, []ChapterCuts{cc}, nil); err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		if got := bookWords(t, s, m.ID); squeeze(got) != squeeze(wordsBefore) {
			t.Fatalf("seed %d: text changed\n%q\n%q", seed, wordsBefore, got)
		}
		if _, _, err := s.UndoSplit(m.ID); err != nil || !reflect.DeepEqual(before, snapshotBook(t, s, m.ID)) {
			t.Fatalf("seed %d: undo is not exact: %v", seed, err)
		}
	}
}

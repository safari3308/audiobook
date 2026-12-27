package book

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// chapterShape is what a split makes of a Chapter, without its scene breaks.
type chapterShape struct {
	Title    string
	Excluded bool
	Words    []string
}

// splitAllFound does what the Chapter Check does with every ticked heading: the split, and for text before the
// first heading the proposal that leaves it out of the narration.
func splitAllFound(t *testing.T, s *Store, id string) []chapterShape {
	t.Helper()
	found, err := s.Scan(t.Context(), id, `(chương|phần)\s*(\d+)`)
	if err != nil {
		t.Fatal(err)
	}
	// What the review shows: the heading the first chapter opens with, and every heading offered.
	offered := []chapterShape{{Title: found.First.Heading}}
	var cuts []ChapterCuts
	var first *FirstChange
	for _, c := range found.Chapters {
		cc := ChapterCuts{Chapter: c.ID}
		for _, m := range c.Matches {
			offered = append(offered, chapterShape{Title: m.Title, Excluded: m.Ticked})
			if m.Ticked {
				cc.Cuts = append(cc.Cuts, Cut{Paragraph: m.Paragraph, Offset: m.Offset, HeadingEnd: m.HeadingEnd, Text: m.Text, Hash: m.Hash})
			}
		}
		if len(cc.Cuts) == 0 {
			continue
		}
		cuts = append(cuts, cc)
		if c.ID == found.First.ID && found.First.Heading == "" {
			title, excluded := "Phần mở đầu", LeaveOut
			first = &FirstChange{Title: &title, Choice: &excluded}
		}
	}
	if len(cuts) > 0 {
		if _, err := s.SplitBulk(id, cuts, first); err != nil {
			t.Fatal(err)
		}
	}
	m, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	out := offered
	for _, cm := range m.Chapters {
		c := open(t, s, id, cm.ID)
		shape := chapterShape{Title: cm.Title, Excluded: cm.Excluded}
		for _, p := range c.Paragraphs {
			if p.Kind != KindBreak {
				shape.Words = append(shape.Words, p.Text())
			}
		}
		out = append(out, shape)
	}
	return out
}

// Scene breaks before, after and between the paragraphs change nothing about where Chapters start, what they are
// called and what is read aloud, whether the Chapter was imported or already holds them.
func TestSceneBreaksDoNotChangeTheSplit(t *testing.T) {
	long := strings.Repeat("Buổi sáng trời trong và gió nhẹ. ", 4)
	for seed := range uint64(150) {
		r := rand.New(rand.NewPCG(seed, 7))
		number := 0
		var plain, broken []NewChapter
		for c := range 1 + r.IntN(3) {
			var paras []RawParagraph
			if r.IntN(3) == 0 {
				paras = append(paras, RawParagraph{Kind: KindText, Text: "Lời nói đầu của tác giả."})
			}
			for range 1 + r.IntN(2) {
				number++
				heading := fmt.Sprintf("Chương %d: Mở đầu.", number)
				if r.IntN(2) == 0 {
					heading += " " + long
				}
				paras = append(paras, RawParagraph{Kind: KindText, Text: heading}, RawParagraph{Kind: KindText, Text: long})
			}
			title := fmt.Sprintf("Phần %c", 'A'+c)
			plain = append(plain, NewChapter{Title: title, Paragraphs: paras})
			with := slices.Clone(paras)
			for _, at := range []int{0, len(with), r.IntN(len(with) + 1)} {
				if r.IntN(2) == 0 || (at == 0 && r.IntN(2) == 0) {
					for range 1 + r.IntN(2) {
						with = slices.Insert(with, min(at, len(with)), RawParagraph{Kind: KindBreak})
					}
				}
			}
			broken = append(broken, NewChapter{Title: title, Paragraphs: with})
		}
		s := newStore(t)
		create := func(chapters []NewChapter) Manifest {
			m, err := s.Create(NewBook{Title: "Sách", Language: "vi", SourceFormat: "txt", SourceFileName: "a.txt", Chapters: chapters})
			if err != nil {
				t.Fatal(err)
			}
			return m
		}
		want := splitAllFound(t, s, create(plain).ID)
		if got := splitAllFound(t, s, create(broken).ID); !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d, imported:\n got %+v\nwant %+v", seed, got, want)
		}
		// The same breaks written into Chapters that are already there.
		m := create(plain)
		for i, cm := range m.Chapters {
			var paras []Paragraph
			for _, rp := range broken[i].Paragraphs {
				if p, ok := buildParagraph(rp.Kind, rp.Text, "vi"); ok {
					paras = append(paras, p)
				}
			}
			reindex(paras)
			if err := s.saveChapter(m.ID, ChapterContent{ID: cm.ID, Paragraphs: paras}); err != nil {
				t.Fatal(err)
			}
		}
		if got := splitAllFound(t, s, m.ID); !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d, written:\n got %+v\nwant %+v", seed, got, want)
		}
	}
}

// A heading with nothing but scene breaks before it is where its chapter already starts. Asking for a cut there
// stops neither the other chapters nor makes the change that goes with it.
func TestACutWithoutTextBeforeItIsLeftOut(t *testing.T) {
	s := newStore(t)
	m, err := s.Create(NewBook{Title: "S", Language: "vi", SourceFormat: "txt", SourceFileName: "a.txt", Chapters: []NewChapter{
		{Title: "A", Paragraphs: []RawParagraph{{Text: "Chương 1."}, {Text: "Một."}, {Text: "Chương 2."}, {Text: "Hai."}}},
		{Title: "B", Paragraphs: []RawParagraph{{Text: "Chương 3."}, {Text: "Ba."}}},
		{Title: "C", Paragraphs: []RawParagraph{{Text: "Trước."}, {Text: "Chương 4."}, {Text: "Bốn."}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 1} {
		c := open(t, s, m.ID, m.Chapters[i].ID)
		paras := append([]Paragraph{sceneBreak()}, c.Paragraphs...)
		if err := s.saveChapter(m.ID, ChapterContent{ID: c.ID, Paragraphs: paras}); err != nil {
			t.Fatal(err)
		}
	}
	cut := func(paragraph int, heading string) Cut {
		return Cut{Paragraph: paragraph, Text: heading, HeadingEnd: len([]rune(heading))}
	}
	title, excluded := "Mở", LeaveOut
	first := &FirstChange{Title: &title, Choice: &excluded}
	only := []ChapterCuts{{Chapter: m.Chapters[1].ID, Cuts: []Cut{cut(1, "Chương 3.")}}}
	if _, err := s.SplitBulk(m.ID, only, nil); err == nil || s.HasUndo(m.ID) {
		t.Fatalf("a split of nothing: %v", err)
	}
	created, err := s.SplitBulk(m.ID, []ChapterCuts{
		{Chapter: m.Chapters[0].ID, Cuts: []Cut{cut(1, "Chương 1."), cut(3, "Chương 2.")}},
		only[0],
		{Chapter: m.Chapters[2].ID, Cuts: []Cut{cut(1, "Chương 4.")}},
	}, first)
	if err != nil || created != 2 {
		t.Fatalf("created %d: %v", created, err)
	}
	after, err := s.Get(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range after.Chapters {
		got = append(got, fmt.Sprintf("%s %t", c.Title, c.Excluded))
	}
	if want := []string{"A false", "Chương 2. false", "B false", "C false", "Chương 4. false"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("chapters %v", got)
	}
}

// A Chapter cut off at a scene break opens with its heading all the same.
func TestAHeadingBehindABreakOpensItsChapter(t *testing.T) {
	s := newStore(t)
	m := makeBook(t, s, NewChapter{Title: "A", Paragraphs: []RawParagraph{{Text: "Đầu."}, {Kind: KindBreak}, {Text: "Chương 2."}, {Text: "Hai."}}})
	made, err := s.SplitMany(m.ID, m.Chapters[0].ID, []int{1})
	if err != nil {
		t.Fatal(err)
	}
	c := open(t, s, m.ID, made[0].ID)
	if made[0].Title != "Chương 2." || c.Paragraphs[0].Kind != KindBreak || c.Paragraphs[1].Kind != KindHeading {
		t.Fatalf("%q %+v", made[0].Title, shape(c.Paragraphs))
	}
}

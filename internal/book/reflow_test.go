package book

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// wall is a long paragraph of dialogue and narration.
func wall(n int) string {
	return strings.Repeat(fmt.Sprintf("“Chuyện số %d đã xong chưa?” Lan hỏi nhỏ. Trời bên ngoài đã tối hẳn từ lâu rồi. ", n), 10)
}

// reflowBook has two Chapters to reflow (the first with formatting), one without long paragraphs, one of scene
// breaks only and an Introduction.
func reflowBook(t *testing.T, s *Store) Manifest {
	t.Helper()
	bold := []Mark{{T: "b", S: 1, E: 7}}
	m, err := s.Create(NewBook{Title: "B", Language: "vi", SourceFormat: "txt", SourceFileName: "b.txt", Introduction: true, Chapters: []NewChapter{
		{Title: "Một", Paragraphs: []RawParagraph{
			{KindHeading, "Một", nil}, {KindText, wall(1), bold}, {KindBreak, "", nil}, {KindBreak, "", nil}, {KindQuote, wall(2), nil}, {KindText, "Hết.", nil}, {KindBreak, "", nil},
		}},
		{Title: "Hai", Paragraphs: []RawParagraph{{KindText, wall(3), nil}, {KindText, wall(4), nil}}},
		{Title: "Ba", Paragraphs: []RawParagraph{{KindText, "Ngắn.", nil}}},
		{Title: "Bốn", Paragraphs: []RawParagraph{{KindText, "Chỗ giữ.", nil}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	// A Chapter of nothing but scene breaks cannot be typed, but a file may hold one.
	breaks := chapterAt(t, s, m, 4)
	breaks.Paragraphs = []Paragraph{sceneBreak(), sceneBreak()}
	if err := s.saveChapter(m.ID, breaks); err != nil {
		t.Fatal(err)
	}
	return m
}

func chapterAt(t *testing.T, s *Store, m Manifest, i int) ChapterContent {
	t.Helper()
	c, err := s.ChapterContent(m.ID, m.Chapters[i].ID)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// chapterFiles is the bytes of every Chapter file, in Book order.
func bookBytes(t *testing.T, s *Store, m Manifest) []string {
	t.Helper()
	dir, _ := s.bookDir(m.ID)
	var out []string
	for _, cm := range m.Chapters {
		data, err := os.ReadFile(filepath.Join(dir, chapters, cm.ID+".json"))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(data))
	}
	return out
}

func flat(c ChapterContent) (out []Sentence) {
	for _, p := range c.Paragraphs {
		out = append(out, p.Sentences...)
	}
	return out
}

func sameSentences(a, b []Sentence) bool {
	return slices.EqualFunc(a, b, func(x, y Sentence) bool { return x.ID == y.ID && x.Text == y.Text && slices.Equal(x.Marks, y.Marks) })
}

func preview(t *testing.T, s *Store, id string, ids ...string) []ReflowChapter {
	t.Helper()
	got, err := s.PreviewReflow(context.Background(), id, ids)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func choices(found []ReflowChapter) []ReflowChoice {
	out := make([]ReflowChoice, len(found))
	for i, f := range found {
		out[i] = ReflowChoice{Chapter: f.Chapter, Version: f.Version, Breaks: f.Breaks}
	}
	return out
}

func TestReflowAndUndo(t *testing.T) {
	s := newStore(t)
	m := reflowBook(t, s)
	before := bookBytes(t, s, m)
	found := preview(t, s, m.ID)
	if len(found) != 2 || found[0].Chapter != m.Chapters[1].ID || found[1].Chapter != m.Chapters[2].ID || found[0].Long != 1 || found[1].Long != 2 || found[0].Paragraphs != 7 {
		t.Fatalf("preview = %+v", found)
	}
	if !slices.Equal(bookBytes(t, s, m), before) || s.HasReflowUndo(m.ID) {
		t.Fatal("a preview changed the Book")
	}
	if one := preview(t, s, m.ID, m.Chapters[2].ID); len(one) != 1 || one[0].Chapter != m.Chapters[2].ID {
		t.Fatalf("one chapter = %+v", one)
	}
	if _, err := s.PreviewReflow(context.Background(), m.ID, []string{"aaaaaaaaaaaa"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown chapter: %v", err)
	}
	stats, err := s.Stats(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := []int{stats[0].Long, stats[1].Long, stats[2].Long, stats[3].Long, stats[4].Long}; !slices.Equal(got, []int{0, 1, 2, 0, 0}) {
		t.Fatalf("long paragraphs = %v", got)
	}

	old := []ChapterContent{chapterAt(t, s, m, 1), chapterAt(t, s, m, 2)}
	changed, err := s.Reflow(m.ID, choices(found))
	if err != nil || changed != 2 {
		t.Fatalf("reflow = %d %v", changed, err)
	}
	for i, at := range []int{1, 2} {
		now := chapterAt(t, s, m, at)
		// Every Sentence keeps its words, formatting and id, which Progress is anchored to.
		if !sameSentences(flat(old[i]), flat(now)) {
			t.Fatalf("chapter %d: the Sentences changed", at)
		}
		if len(now.Paragraphs) != len(old[i].Paragraphs)+len(found[i].Breaks) {
			t.Fatalf("chapter %d: %d paragraphs", at, len(now.Paragraphs))
		}
		// Every old paragraph end is still one, and only text paragraphs were cut.
		if kindsWithoutText(now) != kindsWithoutText(old[i]) {
			t.Fatalf("chapter %d: kinds %s", at, kindsWithoutText(now))
		}
		v, err := s.Version(m.ID, m.Chapters[at].ID, 1)
		if err != nil || !slices.EqualFunc(v.Paragraphs, old[i].Paragraphs, sameParagraph) {
			t.Fatalf("chapter %d: no Version of the text before: %v", at, err)
		}
	}
	if !s.HasReflowUndo(m.ID) {
		t.Fatal("no undo")
	}
	if left := preview(t, s, m.ID); len(left) != 0 {
		t.Fatalf("still to reflow: %+v", left)
	}

	restored, skipped, err := s.UndoReflow(m.ID)
	if err != nil || restored != 2 || skipped != 0 {
		t.Fatalf("undo = %d %d %v", restored, skipped, err)
	}
	if !slices.Equal(bookBytes(t, s, m), before) {
		t.Fatal("undo did not give the same files back")
	}
	if _, _, err := s.UndoReflow(m.ID); !errors.Is(err, ErrNotFound) || s.HasReflowUndo(m.ID) {
		t.Fatalf("undo again: %v", err)
	}
}

// kindsWithoutText is the kinds of the paragraphs that are not body text, in order.
func kindsWithoutText(c ChapterContent) string {
	var out []string
	for _, p := range c.Paragraphs {
		if p.Kind != KindText {
			out = append(out, p.Kind+":"+p.Text())
		}
	}
	return strings.Join(out, "|")
}

func TestReflowRefuses(t *testing.T) {
	s := newStore(t)
	m := reflowBook(t, s)
	before := bookBytes(t, s, m)
	found := preview(t, s, m.ID)
	one, two := choices(found)[0], choices(found)[1]
	with := func(breaks ...int) []ReflowChoice {
		c := two
		c.Chapter, c.Version, c.Breaks = one.Chapter, one.Version, breaks
		return []ReflowChoice{two, c}
	}
	first := chapterAt(t, s, m, 1)
	inHeading := 0
	inQuote := len(first.Paragraphs[0].Sentences) + len(first.Paragraphs[1].Sentences) + 1
	paragraphStart := len(first.Paragraphs[0].Sentences)
	n := len(flat(first))
	for name, bad := range map[string][]ReflowChoice{
		"at the start":        with(inHeading),
		"at a paragraph end":  with(paragraphStart),
		"inside a quote":      with(inQuote),
		"after the last one":  with(n),
		"negative":            with(-1),
		"twice":               with(one.Breaks[0], one.Breaks[0]),
		"chapter twice":       {two, two},
		"introduction":        {{Chapter: m.Chapters[0].ID, Breaks: []int{1}}},
		"nothing":             nil,
		"no breaks in choice": {{Chapter: one.Chapter, Version: one.Version}},
	} {
		if _, err := s.Reflow(m.ID, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	stale := two
	stale.Version = one.Version
	gone := ReflowChoice{Chapter: "aaaaaaaaaaaa", Version: two.Version, Breaks: two.Breaks}
	for name, bad := range map[string][]ReflowChoice{"changed text": {one, stale}, "removed chapter": {one, gone}} {
		if _, err := s.Reflow(m.ID, bad); !errors.Is(err, ErrConflict) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !slices.Equal(bookBytes(t, s, m), before) || s.HasReflowUndo(m.ID) {
		t.Fatal("a refused request changed the Book")
	}
}

func TestReflowRefusesABreakAfterALineBreak(t *testing.T) {
	s := newStore(t)
	raw := strings.TrimSpace(wall(1))
	first := utf8.RuneCountInString("“Chuyện số 1 đã xong chưa?” Lan hỏi nhỏ.")
	m, err := s.Create(NewBook{Title: "B", Language: "vi", SourceFormat: "txt", SourceFileName: "b.txt", Chapters: []NewChapter{
		{Title: "Một", Paragraphs: []RawParagraph{{KindText, raw, []Mark{{T: "br", S: first}}}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	found := preview(t, s, m.ID)
	if len(found) != 1 || slices.Contains(found[0].Breaks, 2) {
		t.Fatalf("preview = %+v", found)
	}
	if _, err := s.Reflow(m.ID, []ReflowChoice{{Chapter: m.Chapters[0].ID, Version: found[0].Version, Breaks: []int{2}}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("after a line break: %v", err)
	}
}

func TestUndoReflowLeavesChangedChapters(t *testing.T) {
	record := func(t *testing.T, s *Store, m Manifest, at int, body string) {
		t.Helper()
		dir, _ := s.bookDir(m.ID)
		if err := os.MkdirAll(filepath.Join(dir, "audio"), dirPerm); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "audio", m.Chapters[at].ID+".json"), []byte(body), filePerm); err != nil {
			t.Fatal(err)
		}
	}
	edit := func(t *testing.T, s *Store, m Manifest, change func([]RawParagraph) []RawParagraph) {
		t.Helper()
		c, err := s.Open(m.ID, m.Chapters[2].ID)
		if err != nil {
			t.Fatal(err)
		}
		var raw []RawParagraph
		for _, p := range c.Paragraphs {
			body, marks := p.Marked()
			raw = append(raw, RawParagraph{Kind: p.Kind, Text: body, Marks: marks})
		}
		if _, err := s.SaveText(m.ID, c.ID, TextSave{Base: c.Version, Title: c.Title, Paragraphs: change(raw), Formatted: true}); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		change            func(t *testing.T, s *Store, m Manifest)
		restored, skipped int
	}{
		"edited": {func(t *testing.T, s *Store, m Manifest) {
			edit(t, s, m, func(p []RawParagraph) []RawParagraph { p[0].Text += " Thêm."; return p })
		}, 1, 1},
		"a paragraph joined": {func(t *testing.T, s *Store, m Manifest) {
			edit(t, s, m, func(p []RawParagraph) []RawParagraph {
				p[0].Text += " " + p[1].Text
				return slices.Delete(p, 1, 2)
			})
		}, 1, 1},
		"formatted": {func(t *testing.T, s *Store, m Manifest) {
			edit(t, s, m, func(p []RawParagraph) []RawParagraph { p[0].Marks = []Mark{{T: "i", S: 0, E: 3}}; return p })
		}, 1, 1},
		"split": {func(t *testing.T, s *Store, m Manifest) {
			if _, err := s.SplitMany(m.ID, m.Chapters[2].ID, []int{2}); err != nil {
				t.Fatal(err)
			}
		}, 1, 1},
		"merged into the one before": {func(t *testing.T, s *Store, m Manifest) {
			if err := s.MergeNext(m.ID, m.Chapters[1].ID); err != nil {
				t.Fatal(err)
			}
		}, 0, 2},
		"deleted": {func(t *testing.T, s *Store, m Manifest) {
			if err := s.DeleteChapter(m.ID, m.Chapters[2].ID); err != nil {
				t.Fatal(err)
			}
			dir, _ := s.bookDir(m.ID)
			if _, err := os.Stat(filepath.Join(dir, reflowDir, chapters, m.Chapters[2].ID+".json")); !os.IsNotExist(err) {
				t.Fatal("the snapshot keeps the text of a deleted Chapter")
			}
		}, 1, 1},
		"narrated anew":   {func(t *testing.T, s *Store, m Manifest) { record(t, s, m, 2, `{"new":1}`) }, 1, 1},
		"narrated before": {func(t *testing.T, s *Store, m Manifest) { record(t, s, m, 1, `{"old":1}`) }, 2, 0},
		"audio cleared": {func(t *testing.T, s *Store, m Manifest) {
			dir, _ := s.bookDir(m.ID)
			if err := os.Remove(filepath.Join(dir, "audio", m.Chapters[1].ID+".json")); err != nil {
				t.Fatal(err)
			}
		}, 2, 0},
		"renamed": {func(t *testing.T, s *Store, m Manifest) {
			title := "Khác"
			if _, err := s.UpdateChapter(m.ID, m.Chapters[2].ID, &title, nil); err != nil {
				t.Fatal(err)
			}
		}, 2, 0},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStore(t)
			m := reflowBook(t, s)
			record(t, s, m, 1, `{"old":1}`) // the first Chapter has audio at the time of the Reflow
			if _, err := s.Reflow(m.ID, choices(preview(t, s, m.ID))); err != nil {
				t.Fatal(err)
			}
			c.change(t, s, m)
			changed, _ := s.Get(m.ID)
			before := bookBytes(t, s, changed)
			restored, skipped, err := s.UndoReflow(m.ID)
			if err != nil || restored != c.restored || skipped != c.skipped {
				t.Fatalf("undo = %d %d %v", restored, skipped, err)
			}
			if c.restored == 0 && !slices.Equal(bookBytes(t, s, changed), before) {
				t.Fatal("a changed Chapter was overwritten")
			}
		})
	}
}

// A Reflow replaces the snapshot of the one before.
// The Introduction is written from the Book details, however long it is.
func TestReflowLeavesTheIntroductionOut(t *testing.T) {
	s := newStore(t)
	m := reflowBook(t, s)
	intro := chapterAt(t, s, m, 0)
	intro.Paragraphs = chapterAt(t, s, m, 2).Paragraphs
	if err := s.saveChapter(m.ID, intro); err != nil {
		t.Fatal(err)
	}
	for _, found := range preview(t, s, m.ID, intro.ID, m.Chapters[2].ID) {
		if found.Chapter == intro.ID {
			t.Fatalf("preview = %+v", found)
		}
	}
}

// A file left behind by a removed Chapter is not written again.
func TestUndoReflowIgnoresAFileWithoutAChapter(t *testing.T) {
	s := newStore(t)
	m := reflowBook(t, s)
	if _, err := s.Reflow(m.ID, choices(preview(t, s, m.ID))); err != nil {
		t.Fatal(err)
	}
	listed, err := s.readManifest(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	gone := listed.Chapters[1].ID
	listed.Chapters = slices.Delete(listed.Chapters, 1, 2)
	if err := s.saveManifest(&listed); err != nil {
		t.Fatal(err)
	}
	restored, skipped, err := s.UndoReflow(m.ID)
	if err != nil || restored != 1 || skipped != 1 {
		t.Fatalf("undo of %s = %d %d %v", gone, restored, skipped, err)
	}
}

func TestReflowReplacesTheSnapshot(t *testing.T) {
	s := newStore(t)
	m := reflowBook(t, s)
	found := preview(t, s, m.ID)
	if _, err := s.Reflow(m.ID, choices(found[:1])); err != nil {
		t.Fatal(err)
	}
	after := bookBytes(t, s, m)
	if _, err := s.Reflow(m.ID, choices(preview(t, s, m.ID))); err != nil {
		t.Fatal(err)
	}
	if restored, skipped, err := s.UndoReflow(m.ID); err != nil || restored != 1 || skipped != 0 {
		t.Fatalf("undo = %d %d %v", restored, skipped, err)
	}
	if !slices.Equal(bookBytes(t, s, m), after) {
		t.Fatal("the first Reflow was taken back too")
	}
}

// A later Reflow that fails leaves the Book and the undo of the one before as they were.
func TestReflowFailureKeepsTheEarlierUndo(t *testing.T) {
	for _, step := range []string{"snapshot-chapter", "snapshot-plan", "snapshot-replace", "snapshot-rename", "version", "chapter"} {
		t.Run(step, func(t *testing.T) {
			s := newStore(t)
			m := reflowBook(t, s)
			before := bookBytes(t, s, m)
			if _, err := s.Reflow(m.ID, choices(preview(t, s, m.ID)[:1])); err != nil {
				t.Fatal(err)
			}
			first := bookBytes(t, s, m)
			hit := stopAt(s, step, 1, false)
			if _, err := s.Reflow(m.ID, choices(preview(t, s, m.ID))); err == nil || !*hit {
				t.Fatalf("not stopped: %v", err)
			}
			s.beforeWrite = nil
			if !slices.Equal(bookBytes(t, s, m), first) {
				t.Fatal("a failed Reflow left changes")
			}
			if restored, skipped, err := s.UndoReflow(m.ID); err != nil || restored != 1 || skipped != 0 {
				t.Fatalf("undo = %d %d %v", restored, skipped, err)
			}
			if !slices.Equal(bookBytes(t, s, m), before) {
				t.Fatal("undo did not give the same files back")
			}
		})
	}
}

// What a stopped program left of an older snapshot is never offered again.
func TestReflowNeverBringsBackAnOlderSnapshot(t *testing.T) {
	s := newStore(t)
	m := reflowBook(t, s)
	dir, err := s.bookDir(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, reflowPrevious)
	if err := os.MkdirAll(old, dirPerm); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, reflowPlan), []byte("[]"), filePerm); err != nil {
		t.Fatal(err)
	}
	stopAt(s, "chapter", 1, false)
	if _, err := s.Reflow(m.ID, choices(preview(t, s, m.ID))); err == nil {
		t.Fatal("no error")
	}
	if s.HasReflowUndo(m.ID) {
		t.Fatal("an older snapshot came back")
	}
}

// A stopped Reflow leaves the snapshot of the one before set aside, with the texts of its Chapters.
func TestReflowSetAsideSnapshotKeepsNoRemovedText(t *testing.T) {
	setAside := func(t *testing.T, s *Store, m Manifest) string {
		t.Helper()
		dir, err := s.bookDir(m.ID)
		if err != nil {
			t.Fatal(err)
		}
		old := filepath.Join(dir, reflowPrevious, chapters)
		if err := os.MkdirAll(old, dirPerm); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(old, m.Chapters[2].ID+".json"), []byte("{}"), filePerm); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	t.Run("Chapter deleted", func(t *testing.T) {
		s := newStore(t)
		m := reflowBook(t, s)
		dir := setAside(t, s, m)
		if err := s.DeleteChapter(m.ID, m.Chapters[2].ID); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, reflowPrevious, chapters, m.Chapters[2].ID+".json")); !os.IsNotExist(err) {
			t.Fatal("the set aside snapshot keeps the text of a deleted Chapter")
		}
	})
	t.Run("undo", func(t *testing.T) {
		s := newStore(t)
		m := reflowBook(t, s)
		if _, err := s.Reflow(m.ID, choices(preview(t, s, m.ID))); err != nil {
			t.Fatal(err)
		}
		dir := setAside(t, s, m)
		if _, _, err := s.UndoReflow(m.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, reflowPrevious)); !os.IsNotExist(err) {
			t.Fatalf("the set aside snapshot stayed: %v", err)
		}
	})
}

// A Reflow that succeeds keeps one snapshot only.
func TestReflowLeavesNoSecondSnapshot(t *testing.T) {
	s := newStore(t)
	m := reflowBook(t, s)
	for _, ids := range [][]string{{m.Chapters[1].ID}, {m.Chapters[2].ID}} {
		if _, err := s.Reflow(m.ID, choices(preview(t, s, m.ID, ids...))); err != nil {
			t.Fatal(err)
		}
	}
	dir, err := s.bookDir(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, reflowPrevious)); !os.IsNotExist(err) {
		t.Fatalf("the earlier snapshot stayed: %v", err)
	}
}

var reflowSteps = []string{"snapshot-chapter", "snapshot-plan", "snapshot-replace", "snapshot-rename", "version", "chapter"}

// stopAt makes the n-th write of a step fail or, with crash, stop the program there.
func stopAt(s *Store, step string, n int, crash bool) *bool {
	hit := false
	s.beforeWrite = func(name string) error {
		if name != step {
			return nil
		}
		if n--; n != 0 {
			return nil
		}
		hit = true
		if crash {
			panic("stop")
		}
		return errors.New("disk full")
	}
	return &hit
}

func stopped(run func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	return run()
}

// A stop at any write leaves either a Book that did not change or one that can be undone.
func TestReflowStopsAtEveryWrite(t *testing.T) {
	for _, step := range reflowSteps {
		for n := 1; n <= 2; n++ {
			if n == 2 && step != "snapshot-chapter" && step != "version" && step != "chapter" {
				continue
			}
			for _, crash := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s %d crash=%v", step, n, crash), func(t *testing.T) {
					s := newStore(t)
					m := reflowBook(t, s)
					before := bookBytes(t, s, m)
					found := preview(t, s, m.ID)
					hit := stopAt(s, step, n, crash)
					err := stopped(func() error { _, err := s.Reflow(m.ID, choices(found)); return err })
					if err == nil || !*hit {
						t.Fatalf("not stopped: %v", err)
					}
					s.beforeWrite = nil
					same := slices.Equal(bookBytes(t, s, m), before)
					if !crash && (!same || s.HasReflowUndo(m.ID)) {
						t.Fatalf("a failed write left changes: same=%v undo=%v", same, s.HasReflowUndo(m.ID))
					}
					if !same {
						if !s.HasReflowUndo(m.ID) {
							t.Fatal("changed and cannot be undone")
						}
						if restored, skipped, err := s.UndoReflow(m.ID); err != nil || restored != 2 || skipped != 0 {
							t.Fatalf("undo = %d %d %v", restored, skipped, err)
						}
						if !slices.Equal(bookBytes(t, s, m), before) {
							t.Fatal("undo did not give the same files back")
						}
					}
					// The same request works afterwards.
					if _, err := s.Reflow(m.ID, choices(preview(t, s, m.ID))); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}

// When a written Chapter cannot be put back after a failure, the snapshot stays for Undo.
func TestReflowKeepsTheSnapshotWhenItCannotTakeBack(t *testing.T) {
	s := newStore(t)
	m := reflowBook(t, s)
	before := bookBytes(t, s, m)
	found := preview(t, s, m.ID)
	writes := 0
	s.beforeWrite = func(step string) error {
		if step == "chapter" {
			writes++
		}
		if step == "restore" || step == "chapter" && writes == 2 {
			return errors.New("disk full")
		}
		return nil
	}
	if _, err := s.Reflow(m.ID, choices(found)); err == nil {
		t.Fatal("no error")
	}
	s.beforeWrite = nil
	if restored, _, err := s.UndoReflow(m.ID); err != nil || restored != 2 {
		t.Fatalf("undo = %d %v", restored, err)
	}
	if !slices.Equal(bookBytes(t, s, m), before) {
		t.Fatal("undo did not give the same files back")
	}
}

// An undo that stops can be run again.
func TestUndoReflowStopsAtEveryWrite(t *testing.T) {
	for _, step := range []string{"restore", "remove-snapshot"} {
		for n := 1; n <= 2; n++ {
			if n == 2 && step != "restore" {
				continue
			}
			for _, crash := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s %d crash=%v", step, n, crash), func(t *testing.T) {
					s := newStore(t)
					m := reflowBook(t, s)
					before := bookBytes(t, s, m)
					if _, err := s.Reflow(m.ID, choices(preview(t, s, m.ID))); err != nil {
						t.Fatal(err)
					}
					hit := stopAt(s, step, n, crash)
					err := stopped(func() error { _, _, err := s.UndoReflow(m.ID); return err })
					if err == nil || !*hit {
						t.Fatalf("not stopped: %v", err)
					}
					s.beforeWrite = nil
					if restored, skipped, err := s.UndoReflow(m.ID); err != nil || restored != 2 || skipped != 0 {
						t.Fatalf("undo = %d %d %v", restored, skipped, err)
					}
					if !slices.Equal(bookBytes(t, s, m), before) {
						t.Fatal("undo did not give the same files back")
					}
				})
			}
		}
	}
}

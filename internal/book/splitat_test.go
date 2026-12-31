package book

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode"
)

func chapterBytes(t *testing.T, s *Store, id, cid string) string {
	t.Helper()
	var data string
	if err := s.db.QueryRow(`SELECT content_json FROM chapter_contents WHERE book_id = ? AND chapter_id = ?`, id, cid).Scan(&data); err != nil {
		t.Fatal(err)
	}
	return data
}

// at asks for a split before the given character of a paragraph.
func at(t *testing.T, s *Store, id, cid string, paragraph, offset int) SplitPlace {
	t.Helper()
	c := open(t, s, id, cid)
	text := c.Paragraphs[paragraph].Text()
	return SplitPlace{Base: c.Version, Paragraph: paragraph, Text: text, Before: string([]rune(text)[:offset])}
}

func inOrder(paras ...[]Paragraph) string {
	var b strings.Builder
	for _, ps := range paras {
		for _, p := range ps {
			for _, r := range p.Text() {
				if !unicode.IsSpace(r) {
					b.WriteRune(r)
				}
			}
		}
	}
	return b.String()
}

func TestSplitAtAShortParagraphMakesItTheTitle(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	meta, err := s.SplitAt(m.ID, cid, at(t, s, m.ID, cid, 2, 0))
	if err != nil {
		t.Fatal(err)
	}
	tail := open(t, s, m.ID, meta.ID)
	if meta.Title != "Hết." || !tail.HeadingTitle || tail.Paragraphs[0].Kind != KindHeading || !tail.UndoSplit {
		t.Fatalf("new chapter = %+v", tail)
	}
	if head := open(t, s, m.ID, cid); len(head.Paragraphs) != 2 || head.UndoSplit {
		t.Fatalf("head = %+v", head)
	}
	got, _ := s.Get(m.ID)
	if len(got.Chapters) != 3 || got.Chapters[1].ID != meta.ID {
		t.Fatalf("order = %+v", got.Chapters)
	}
}

func TestSplitInsideALongParagraph(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	long := "Một câu. " + strings.Repeat("rất dài ", 20) + "hết."
	odd(t, s, m.ID, cid, []Paragraph{cut(KindText, long)})
	meta, err := s.SplitAt(m.ID, cid, at(t, s, m.ID, cid, 0, len([]rune("Một câu. "))))
	if err != nil {
		t.Fatal(err)
	}
	tail := open(t, s, m.ID, meta.ID)
	if tail.HeadingTitle || tail.Paragraphs[0].Kind != KindText || !strings.HasSuffix(meta.Title, "…") {
		t.Fatalf("new chapter = %+v", tail)
	}
	if head := open(t, s, m.ID, cid); head.Paragraphs[0].Text() != "Một câu." {
		t.Fatalf("head = %+v", head)
	}
}

func TestSplitAtRefusals(t *testing.T) {
	s := newStore(t)
	nb := sample()
	nb.Introduction = true
	m, err := s.Create(nb)
	if err != nil {
		t.Fatal(err)
	}
	intro, cid := m.Chapters[0].ID, m.Chapters[1].ID
	start, end := at(t, s, m.ID, cid, 0, 0), at(t, s, m.ID, cid, 2, len([]rune("Hết.")))
	old := at(t, s, m.ID, cid, 1, 0)
	old.Base = "x.y"
	gone := at(t, s, m.ID, cid, 1, 0)
	gone.Text = "Chữ khác."
	wrong := at(t, s, m.ID, cid, 1, 3)
	wrong.Before = "Khác"
	out := at(t, s, m.ID, cid, 1, 0)
	out.Paragraph = 9
	before := files(t, s, m.ID)
	for name, c := range map[string]struct {
		cid   string
		place SplitPlace
		want  error
	}{
		"start":        {cid, start, ErrInvalid},
		"end":          {cid, end, ErrInvalid},
		"introduction": {intro, at(t, s, m.ID, intro, 1, 0), ErrInvalid},
		"old base":     {cid, old, ErrConflict},
		"other text":   {cid, gone, ErrConflict},
		"other before": {cid, wrong, ErrConflict},
		"no paragraph": {cid, out, ErrConflict},
		"no chapter":   {"aaaaaaaaaaaa", old, ErrNotFound},
	} {
		if _, err := s.SplitAt(m.ID, c.cid, c.place); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !reflect.DeepEqual(files(t, s, m.ID), before) {
		t.Fatal("a refused split wrote files")
	}
	// The end of a paragraph is the start of the next one.
	meta, err := s.SplitAt(m.ID, cid, at(t, s, m.ID, cid, 1, len([]rune("Tôi đi học. Trời mưa."))))
	if err != nil || meta.Title != "Hết." {
		t.Fatalf("meta = %+v %v", meta, err)
	}
}

func TestUndoSplitAtIsOfferedUntilTheNextChange(t *testing.T) {
	changes := map[string]func(s *Store, id, head, tail string) error{
		"text of the head": func(s *Store, id, head, _ string) error { write(t, s, id, head, "Đổi."); return nil },
		"text of the tail": func(s *Store, id, _, tail string) error { write(t, s, id, tail, "Đổi."); return nil },
		"title": func(s *Store, id, head, _ string) error {
			title := "Tên khác"
			_, err := s.UpdateChapter(id, head, &title, nil)
			return err
		},
		"removed": func(s *Store, id, _, tail string) error { return s.DeleteChapter(id, tail) },
		"moved apart": func(s *Store, id, _, tail string) error {
			_, err := s.SplitMany(id, tail, []int{1})
			return err
		},
	}
	for name, change := range changes {
		s := newStore(t)
		m := mustCreate(t, s)
		cid := m.Chapters[0].ID
		meta, err := s.SplitAt(m.ID, cid, at(t, s, m.ID, cid, 1, 0))
		if err != nil {
			t.Fatal(err)
		}
		if err := change(s, m.ID, cid, meta.ID); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if name != "removed" && open(t, s, m.ID, meta.ID).UndoSplit {
			t.Fatalf("%s: undo is still offered", name)
		}
		before := files(t, s, m.ID)
		if err := s.UndoSplitAt(m.ID, meta.ID); !errors.Is(err, ErrConflict) && !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s: %v", name, err)
		}
		if !reflect.DeepEqual(files(t, s, m.ID), before) {
			t.Fatalf("%s: a refused undo wrote files", name)
		}
	}
	s := newStore(t)
	m := mustCreate(t, s)
	if err := s.UndoSplitAt(m.ID, m.Chapters[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nothing to undo: %v", err)
	}
}

// A split at the cursor has its own Undo: the one of the latest Bulk Split is left as it is.
func TestSplitAtKeepsTheBulkUndo(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	if _, err := s.SplitBulk(m.ID, []ChapterCuts{{Chapter: cid, Paragraphs: []int{2}}}, nil); err != nil {
		t.Fatal(err)
	}
	meta, err := s.SplitAt(m.ID, cid, at(t, s, m.ID, cid, 1, 0))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UndoSplitAt(m.ID, meta.ID); err != nil {
		t.Fatal(err)
	}
	if !s.HasUndo(m.ID) {
		t.Fatal("the bulk undo is gone")
	}
	if _, _, err := s.UndoSplit(m.ID); err != nil {
		t.Fatal(err)
	}
}

// Whatever the place: no word is lost, and Undo gives the chapter back byte for byte, with its versions.
func TestSplitAtProperty(t *testing.T) {
	words := []string{"trời", "mưa.", "Tôi", "học!", "“Hết”", "5.", "A.", "…", "rất", "dài,"}
	r := rand.New(rand.NewPCG(3, 4))
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	for round := range 200 {
		var paras []Paragraph
		for n := range 1 + r.IntN(5) {
			kind := KindText
			if r.IntN(4) == 0 {
				kind = KindHeading
			}
			texts := []string{fmt.Sprintf("%d", n)}
			for range r.IntN(30) {
				w := words[r.IntN(len(words))]
				if r.IntN(3) == 0 {
					texts = append(texts, w)
				} else {
					texts[len(texts)-1] += " " + w
				}
			}
			if kind == KindHeading {
				texts = []string{strings.Join(texts, " ")}
			}
			paras = append(paras, cut(kind, texts...))
		}
		odd(t, s, m.ID, cid, paras)
		write(t, s, m.ID, cid, "Cũ.") // gives the chapter a version
		odd(t, s, m.ID, cid, paras)
		had := versionTexts(t, s, m.ID, cid)
		manifestBefore, _ := s.Get(m.ID)
		bytes := chapterBytes(t, s, m.ID, cid)

		paragraph := r.IntN(len(paras))
		offset := r.IntN(len([]rune(paras[paragraph].Text())))
		meta, err := s.SplitAt(m.ID, cid, at(t, s, m.ID, cid, paragraph, offset))
		if paragraph == 0 && offset == 0 {
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("round %d: %v", round, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("round %d: %v (%d/%d %+v)", round, err, paragraph, offset, paras)
		}
		head, tail := open(t, s, m.ID, cid), open(t, s, m.ID, meta.ID)
		if got, want := inOrder(head.Paragraphs, tail.Paragraphs), inOrder(paras); got != want {
			t.Fatalf("round %d: text = %q, want %q", round, got, want)
		}
		if len(versions(t, s, m.ID, cid)) != 0 {
			t.Fatalf("round %d: the versions were not started anew", round)
		}
		if err := s.UndoSplitAt(m.ID, meta.ID); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		if chapterBytes(t, s, m.ID, cid) != bytes {
			t.Fatalf("round %d: not byte for byte", round)
		}
		after, _ := s.Get(m.ID)
		if !reflect.DeepEqual(after.Chapters, manifestBefore.Chapters) {
			t.Fatalf("round %d: chapters = %+v", round, after.Chapters)
		}
		if got := versionTexts(t, s, m.ID, cid); !reflect.DeepEqual(got, had) {
			t.Fatalf("round %d: versions = %v, want %v", round, got, had)
		}
		if _, err := os.Stat(filepath.Join(s.dir, m.ID, chapters, meta.ID+".json")); !os.IsNotExist(err) {
			t.Fatalf("round %d: the new chapter is still there", round)
		}
	}
}

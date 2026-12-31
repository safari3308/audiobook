package book

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// files snapshots the SQLite rows of a book, so a test can prove that nothing was written.
func files(t *testing.T, s *Store, id string) map[string]string {
	t.Helper()
	out := map[string]string{}
	var updated string
	if err := s.db.QueryRow(`SELECT updated_at FROM books WHERE id = ?`, id).Scan(&updated); err != nil {
		t.Fatal(err)
	}
	out["book:updated_at"] = updated
	rows, err := s.db.Query(`SELECT id, ord, title, excluded, text_only, opening_pages, kind, edited, text_hash FROM chapters WHERE book_id = ? ORDER BY ord`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid, title, kind, hash string
		var ord, ex, to, op, ed int
		if err := rows.Scan(&cid, &ord, &title, &ex, &to, &op, &kind, &ed, &hash); err != nil {
			t.Fatal(err)
		}
		out["ch:"+cid] = fmt.Sprintf("%d|%s|%d|%d|%d|%s|%d|%s", ord, title, ex, to, op, kind, ed, hash)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	_ = rows.Close()
	crows, err := s.db.Query(`SELECT chapter_id, content_json FROM chapter_contents WHERE book_id = ?`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer crows.Close()
	for crows.Next() {
		var cid, raw string
		if err := crows.Scan(&cid, &raw); err != nil {
			t.Fatal(err)
		}
		out["content:"+cid] = raw
	}
	if err := crows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func open(t *testing.T, s *Store, id, cid string) OpenChapter {
	t.Helper()
	c, err := s.Open(id, cid)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// editorOf is what the editor holds for an opened chapter: the title line, the switch and the text below.
func editorOf(c OpenChapter) TextSave {
	save := TextSave{Base: c.Version, Title: c.Title, Formatted: true}
	paras := c.Paragraphs
	if c.HeadingTitle {
		save.Title, save.ReadAloud, paras = paras[0].Text(), true, paras[1:]
	}
	for _, p := range paras {
		body, marks := p.Marked()
		save.Paragraphs = append(save.Paragraphs, RawParagraph{Kind: p.Kind, Text: body, Marks: marks})
	}
	return save
}

func mustSave(t *testing.T, s *Store, id, cid string, save TextSave) OpenChapter {
	t.Helper()
	got, err := s.SaveText(id, cid, save)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func sentences(paras []Paragraph) [][]string {
	out := make([][]string, len(paras))
	for i, p := range paras {
		out[i] = []string{p.Kind}
		for _, s := range p.Sentences {
			out[i] = append(out[i], s.Text)
		}
	}
	return out
}

// odd puts paragraphs into a chapter whose sentences are cut as buildParagraph would never cut them.
func odd(t *testing.T, s *Store, id, cid string, paras []Paragraph) {
	t.Helper()
	if err := s.saveChapter(id, ChapterContent{ID: cid, Paragraphs: paras}); err != nil {
		t.Fatal(err)
	}
}

func cut(kind string, texts ...string) Paragraph {
	p := Paragraph{Kind: kind}
	for _, t := range texts {
		p.Sentences = append(p.Sentences, Sentence{Text: t})
	}
	return p
}

func TestSaveWithoutAChangeWritesNothing(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	odd(t, s, m.ID, m.Chapters[0].ID, []Paragraph{
		cut(KindHeading, "Một"), cut(KindText, "Một câu. Hai câu."), cut(KindText, "Nửa", "câu."),
	})
	before := files(t, s, m.ID)
	for _, cm := range m.Chapters {
		c := open(t, s, m.ID, cm.ID)
		got := mustSave(t, s, m.ID, cm.ID, editorOf(c))
		if !reflect.DeepEqual(got, c) {
			t.Fatalf("answer = %+v, want %+v", got, c)
		}
	}
	if !reflect.DeepEqual(files(t, s, m.ID), before) {
		t.Fatal("opening and saving unchanged chapters wrote files")
	}
}

func TestSaveKeepsUntouchedSentencesAndBuildsTheOthers(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	odd(t, s, m.ID, cid, []Paragraph{cut(KindText, "A. B.", "C"), cut(KindText, "Giữa."), cut(KindText, "D. E.")})
	save := editorOf(open(t, s, m.ID, cid))
	save.Paragraphs[1].Text = "Giữa mới. Câu hai."
	save.Paragraphs = append(save.Paragraphs, RawParagraph{Kind: KindText, Text: "  "}, RawParagraph{Kind: "verse", Text: " Thêm   vào. "})
	got := mustSave(t, s, m.ID, cid, save)
	want := [][]string{{"text", "A. B.", "C"}, {"text", "Giữa mới.", "Câu hai."}, {"text", "D. E."}, {"text", "Thêm vào."}}
	if !reflect.DeepEqual(sentences(got.Paragraphs), want) {
		t.Fatalf("sentences = %v", sentences(got.Paragraphs))
	}
	_, c, _ := s.Chapter(m.ID, cid)
	for n, id := 0, 0; n < len(c.Paragraphs); n++ {
		for _, sent := range c.Paragraphs[n].Sentences {
			if !strings.HasSuffix(sent.ID, fmt.Sprintf("-%d", id)) {
				t.Fatalf("ids are not positions: %+v", c.Paragraphs)
			}
			id++
		}
	}
}

func TestSaveConflicts(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	first := open(t, s, m.ID, cid)
	mine, theirs := editorOf(first), editorOf(first)
	mine.Paragraphs[0].Text = "Của tôi."
	theirs.Paragraphs[0].Text = "Của bạn."
	saved := mustSave(t, s, m.ID, cid, theirs)
	before := files(t, s, m.ID)
	if _, err := s.SaveText(m.ID, cid, mine); !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v", err)
	}
	// An old base for a title change, when only the text changed meanwhile, overwrites nothing either.
	title := editorOf(first)
	title.Title = "Tên mới"
	if _, err := s.SaveText(m.ID, cid, title); !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v", err)
	}
	if !reflect.DeepEqual(files(t, s, m.ID), before) {
		t.Fatal("a refused save wrote files")
	}
	// The same save again, after its answer was lost, is not a conflict.
	if got := mustSave(t, s, m.ID, cid, theirs); got.Version != saved.Version {
		t.Fatalf("version = %q, want %q", got.Version, saved.Version)
	}
}

func TestSaveTitleLine(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	c := open(t, s, m.ID, cid)
	if c.HeadingTitle {
		t.Fatal(`"Chương một" does not give the title "Một"`)
	}

	// Turning Read title aloud on puts the title into the text as its opening heading.
	save := editorOf(c)
	save.ReadAloud = true
	c = mustSave(t, s, m.ID, cid, save)
	if !c.HeadingTitle || c.Title != "Một" || c.Paragraphs[0].Kind != KindHeading || c.Paragraphs[0].Text() != "Một" || len(c.Paragraphs) != 4 {
		t.Fatalf("read aloud on: %+v", c)
	}
	// Changing the shared line changes both.
	save = editorOf(c)
	save.Title = "Chương 5:"
	c = mustSave(t, s, m.ID, cid, save)
	if !c.HeadingTitle || c.Title != "Chương 5" || c.Paragraphs[0].Text() != "Chương 5:" {
		t.Fatalf("shared line: %+v", c)
	}
	// Turning it off takes the heading out and keeps the title.
	save = editorOf(c)
	save.ReadAloud, save.Title = false, c.Title
	c = mustSave(t, s, m.ID, cid, save)
	if c.HeadingTitle || c.Title != "Chương 5" || len(c.Paragraphs) != 3 {
		t.Fatalf("read aloud off: %+v", c)
	}
	// A title that is not read aloud leaves the text alone.
	save = editorOf(c)
	save.Title = "  Khác  "
	after := mustSave(t, s, m.ID, cid, save)
	if after.Title != "Khác" || !reflect.DeepEqual(after.Paragraphs, c.Paragraphs) {
		t.Fatalf("title only: %+v", after)
	}
}

// A heading longer than a title may be is still the title line, and saving the text keeps both as they are.
func TestSaveLongHeadingTitle(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	long := strings.Repeat("dài ", 40) + "hết"
	odd(t, s, m.ID, cid, []Paragraph{cut(KindHeading, long), cut(KindText, "Nội dung.")})
	title := splitTitle(long)
	if _, err := s.UpdateChapter(m.ID, cid, &title, nil); err != nil {
		t.Fatal(err)
	}
	c := open(t, s, m.ID, cid)
	if !c.HeadingTitle {
		t.Fatal("the truncated title comes from the heading")
	}
	save := editorOf(c)
	save.Paragraphs[0].Text = "Nội dung khác."
	got := mustSave(t, s, m.ID, cid, save)
	if got.Title != title || got.Paragraphs[0].Text() != long {
		t.Fatalf("got %q / %q", got.Title, got.Paragraphs[0].Text())
	}
}

// Saving the text never rewrites a title that the author did not touch, whatever punctuation it has.
func TestSaveKeepsAnUntouchedSharedTitle(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	odd(t, s, m.ID, cid, []Paragraph{cut(KindHeading, "Hết."), cut(KindText, "Một.")})
	title := "Hết:"
	if _, err := s.UpdateChapter(m.ID, cid, &title, nil); err != nil {
		t.Fatal(err)
	}
	save := editorOf(open(t, s, m.ID, cid))
	save.Paragraphs[0].Text = "Hai."
	if got := mustSave(t, s, m.ID, cid, save); got.Title != title {
		t.Fatalf("title = %q", got.Title)
	}
}

func TestSaveRefusesBadRequests(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	c := open(t, s, m.ID, cid)
	empty := editorOf(c)
	empty.Paragraphs = []RawParagraph{{Kind: KindText, Text: "  [3] "}}
	untitled := editorOf(c)
	untitled.Title = "  "
	before := files(t, s, m.ID)
	for _, save := range []TextSave{empty, untitled} {
		if _, err := s.SaveText(m.ID, cid, save); !errors.Is(err, ErrInvalid) {
			t.Fatalf("err = %v", err)
		}
	}
	if _, err := s.SaveText(m.ID, "aaaaaaaaaaaa", editorOf(c)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if _, err := s.Open(m.ID, "aaaaaaaaaaaa"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if !reflect.DeepEqual(files(t, s, m.ID), before) {
		t.Fatal("a refused save wrote files")
	}
	// A title that is read aloud is text enough.
	head := editorOf(c)
	head.ReadAloud, head.Paragraphs = true, nil
	if got := mustSave(t, s, m.ID, cid, head); len(got.Paragraphs) != 1 {
		t.Fatalf("paragraphs = %+v", got.Paragraphs)
	}
}

func TestSaveMarksTheIntroductionEdited(t *testing.T) {
	s := newStore(t)
	nb := sample()
	nb.Introduction = true
	m, err := s.Create(nb)
	if err != nil {
		t.Fatal(err)
	}
	cid := m.Chapters[0].ID
	c := open(t, s, m.ID, cid)
	mustSave(t, s, m.ID, cid, editorOf(c))
	if got, _ := s.Get(m.ID); got.Chapters[0].Edited {
		t.Fatal("an unchanged Introduction is not edited")
	}
	save := editorOf(c)
	save.Paragraphs[0].Text = "Lời tôi viết."
	if got := mustSave(t, s, m.ID, cid, save); !got.Edited {
		t.Fatal("want edited")
	}
	if got, _ := s.Get(m.ID); !got.Chapters[0].Edited {
		t.Fatal("want edited in the manifest")
	}
}

// Random chapters, random editing: paragraphs that are not touched keep their sentences exactly, the saved
// text is the typed text, and saving it again writes nothing.
func TestSaveProperty(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	words := []string{"trời", "mưa.", "Tôi", "đi", "học!", "“Hết”", "5.", "ông", "Dr.", "A.", "…", "***"}
	r := rand.New(rand.NewPCG(1, 2))
	phrase := func() string {
		var out []string
		for range 1 + r.IntN(6) {
			out = append(out, words[r.IntN(len(words))])
		}
		return strings.Join(out, " ")
	}
	for round := range 200 {
		var paras []Paragraph
		for n := range 1 + r.IntN(8) {
			texts := []string{fmt.Sprintf("%d %s", n, phrase())}
			for range r.IntN(3) {
				texts = append(texts, phrase())
			}
			paras = append(paras, cut(KindText, texts...))
		}
		odd(t, s, m.ID, cid, paras)
		save := editorOf(open(t, s, m.ID, cid))
		kept := map[string]Paragraph{}
		for _, p := range paras {
			kept[p.Text()] = p
		}
		for range 1 + r.IntN(4) {
			at := r.IntN(len(save.Paragraphs) + 1)
			switch r.IntN(4) {
			case 0:
				save.Paragraphs = slices.Insert(save.Paragraphs, at, RawParagraph{Kind: KindText, Text: "mới " + phrase()})
			case 1:
				if at < len(save.Paragraphs) && len(save.Paragraphs) > 1 {
					save.Paragraphs = slices.Delete(save.Paragraphs, at, at+1)
				}
			case 2:
				if at < len(save.Paragraphs) {
					delete(kept, save.Paragraphs[at].Text)
					save.Paragraphs[at].Text += " thêm " + phrase()
				}
			case 3: // a move
				if at < len(save.Paragraphs) {
					p := save.Paragraphs[at]
					save.Paragraphs = slices.Delete(save.Paragraphs, at, at+1)
					save.Paragraphs = slices.Insert(save.Paragraphs, r.IntN(len(save.Paragraphs)+1), p)
				}
			}
		}
		got, err := s.SaveText(m.ID, cid, save)
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		if len(got.Paragraphs) != len(save.Paragraphs) {
			t.Fatalf("round %d: %d paragraphs, typed %d", round, len(got.Paragraphs), len(save.Paragraphs))
		}
		for i, p := range got.Paragraphs {
			if p.Text() != save.Paragraphs[i].Text {
				t.Fatalf("round %d: paragraph %d = %q, typed %q", round, i, p.Text(), save.Paragraphs[i].Text)
			}
			if old, ok := kept[p.Text()]; ok && !reflect.DeepEqual(sentences([]Paragraph{p}), sentences([]Paragraph{old})) {
				t.Fatalf("round %d: an untouched paragraph changed: %v, was %v", round, sentences([]Paragraph{p}), sentences([]Paragraph{old}))
			}
		}
		before := files(t, s, m.ID)
		mustSave(t, s, m.ID, cid, editorOf(got))
		if !reflect.DeepEqual(files(t, s, m.ID), before) {
			t.Fatalf("round %d: saving the answer again wrote files", round)
		}
	}
}

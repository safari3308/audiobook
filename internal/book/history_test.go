package book

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"
)

// clock makes the Store's time move only when a test says so.
func clock(s *Store) func(time.Duration) {
	now := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	return func(d time.Duration) { now = now.Add(d) }
}

// write saves text on top of what the chapter holds now.
func write(t *testing.T, s *Store, id, cid, text string) OpenChapter {
	t.Helper()
	save := editorOf(open(t, s, id, cid))
	save.Paragraphs = []RawParagraph{{Kind: KindText, Text: text}}
	return mustSave(t, s, id, cid, save)
}

func versions(t *testing.T, s *Store, id, cid string) []VersionInfo {
	t.Helper()
	v, err := s.Versions(id, cid)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func versionTexts(t *testing.T, s *Store, id, cid string) []string {
	t.Helper()
	var out []string
	for _, info := range versions(t, s, id, cid) {
		v, err := s.Version(id, cid, info.N)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, v.Paragraphs[len(v.Paragraphs)-1].Text())
	}
	return out
}

func TestAVersionPerEditingSession(t *testing.T) {
	s := newStore(t)
	pass := clock(s)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	pass(time.Minute) // right after the import is still a first session
	for session := range 3 {
		for key := range 5 {
			write(t, s, m.ID, cid, fmt.Sprintf("Lần %d phím %d.", session, key))
			pass(9 * time.Minute)
		}
		pass(2 * time.Minute)
	}
	got := versionTexts(t, s, m.ID, cid)
	want := []string{"Lần 1 phím 4.", "Lần 0 phím 4.", "Hết."}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("versions = %v, want %v", got, want)
	}
	if v := versions(t, s, m.ID, cid); v[0].Time.IsZero() || v[0].Title != "Một" || v[0].N <= v[1].N {
		t.Fatalf("info = %+v", v)
	}
}

func TestOnlyTenVersionsAreKeptAndTheySurviveARestart(t *testing.T) {
	s := newStore(t)
	pass := clock(s)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	for n := range 15 {
		write(t, s, m.ID, cid, fmt.Sprintf("Lần %d.", n))
		pass(time.Hour)
	}
	again, err := NewStore(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	got := versionTexts(t, again, m.ID, cid)
	if len(got) != 10 || got[0] != "Lần 13." || got[9] != "Lần 4." {
		t.Fatalf("versions = %v", got)
	}
}

func TestRestoreAndRestoreBack(t *testing.T) {
	s := newStore(t)
	pass := clock(s)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	for n := range 3 {
		write(t, s, m.ID, cid, fmt.Sprintf("Lần %d.", n))
		pass(time.Hour)
	}
	present := open(t, s, m.ID, cid)
	list := versions(t, s, m.ID, cid)
	if len(list) != 3 {
		t.Fatalf("versions = %+v", list)
	}
	old, err := s.Restore(m.ID, cid, list[2].N, present.Version)
	if err != nil {
		t.Fatal(err)
	}
	if len(old.Paragraphs) != 3 {
		t.Fatalf("first version = %+v", old.Paragraphs)
	}
	newest := versions(t, s, m.ID, cid)[0]
	back, err := s.Restore(m.ID, cid, newest.N, old.Version)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, present) {
		t.Fatalf("back = %+v, want %+v", back, present)
	}
	// A restore typed on another text overwrites nothing.
	if _, err := s.Restore(m.ID, cid, list[2].N, old.Version); !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v", err)
	}
	for _, n := range []int{0, 99} {
		if _, err := s.Restore(m.ID, cid, n, back.Version); !errors.Is(err, ErrNotFound) {
			t.Fatalf("restore %d: %v", n, err)
		}
		if _, err := s.Version(m.ID, cid, n); !errors.Is(err, ErrNotFound) {
			t.Fatalf("version %d: %v", n, err)
		}
	}
	// Restoring what is already there writes nothing.
	before := files(t, s, m.ID)
	same := versions(t, s, m.ID, cid)[1]
	v, _ := s.Version(m.ID, cid, same.N)
	if v.Paragraphs[0].Text() != back.Paragraphs[0].Text() {
		t.Fatalf("version = %+v", v)
	}
	if _, err := s.Restore(m.ID, cid, same.N, back.Version); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(files(t, s, m.ID), before) {
		t.Fatal("restoring the present text wrote files")
	}
}

func TestKeepingTheOtherText(t *testing.T) {
	s := newStore(t)
	clock(s)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	first := write(t, s, m.ID, cid, "Đầu.")
	mine := editorOf(first)
	mine.Paragraphs[0].Text = "Của tôi."
	write(t, s, m.ID, cid, "Của bạn.")

	// "Use the other text": mine becomes a version.
	if err := s.KeepVersion(m.ID, cid, mine); err != nil {
		t.Fatal(err)
	}
	if got := versionTexts(t, s, m.ID, cid)[0]; got != "Của tôi." {
		t.Fatalf("kept = %q", got)
	}
	// "Keep mine": theirs becomes a version, although this is the same session.
	mine.Base, mine.Keep = open(t, s, m.ID, cid).Version, true
	mustSave(t, s, m.ID, cid, mine)
	if got := versionTexts(t, s, m.ID, cid)[0]; got != "Của bạn." {
		t.Fatalf("kept = %q", got)
	}
	if err := s.KeepVersion(m.ID, cid, TextSave{Title: "T"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	if err := s.KeepVersion(m.ID, "aaaaaaaaaaaa", mine); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func hasHistory(s *Store, id, cid string) bool {
	var n int
	_ = s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM chapter_history WHERE book_id = ? AND chapter_id = ?) +
		(SELECT COUNT(*) FROM chapter_edit_sessions WHERE book_id = ? AND chapter_id = ?)`, id, cid, id, cid).Scan(&n)
	return n > 0
}

func TestChangesOfStructureStartTheVersionsAnew(t *testing.T) {
	for name, change := range map[string]func(s *Store, id, cid string) error{
		"split all matches": func(s *Store, id, cid string) error { _, err := s.SplitMany(id, cid, []int{1}); return err },
		"merge":             func(s *Store, id, cid string) error { return s.MergeNext(id, cid) },
		"delete":            func(s *Store, id, cid string) error { return s.DeleteChapter(id, cid) },
	} {
		s := newStore(t)
		m := mustCreate(t, s)
		cid := m.Chapters[0].ID
		save := editorOf(open(t, s, m.ID, cid))
		save.Paragraphs[0].Text = "Đổi."
		mustSave(t, s, m.ID, cid, save)
		if !hasHistory(s, m.ID, cid) {
			t.Fatalf("%s: no history", name)
		}
		if err := change(s, m.ID, cid); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if hasHistory(s, m.ID, cid) {
			t.Fatalf("%s: the old versions are still there", name)
		}
	}
}

func TestUndoOfABulkSplitBringsTheVersionsBack(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	write(t, s, m.ID, cid, "Đổi.")
	save := editorOf(open(t, s, m.ID, cid))
	save.Paragraphs = append(save.Paragraphs, RawParagraph{Kind: KindText, Text: "Thêm."})
	mustSave(t, s, m.ID, cid, save)
	want := versionTexts(t, s, m.ID, cid)
	if _, err := s.SplitBulk(m.ID, []ChapterCuts{{Chapter: cid, Paragraphs: []int{1}}}, nil); err != nil {
		t.Fatal(err)
	}
	if hasHistory(s, m.ID, cid) {
		t.Fatal("the old versions are still there")
	}
	if _, _, err := s.UndoSplit(m.ID); err != nil {
		t.Fatal(err)
	}
	if got := versionTexts(t, s, m.ID, cid); !reflect.DeepEqual(got, want) {
		t.Fatalf("versions = %v, want %v", got, want)
	}
}

// The text that "Use Book details" replaces was written by hand, so it is kept.
func TestRewritingAnEditedIntroductionKeepsItsText(t *testing.T) {
	s := newStore(t)
	nb := sample()
	nb.Introduction = true
	m, err := s.Create(nb)
	if err != nil {
		t.Fatal(err)
	}
	cid := m.Chapters[0].ID
	write(t, s, m.ID, cid, "Lời tôi viết.")
	if _, err := s.AddIntroduction(m.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := versionTexts(t, s, m.ID, cid)[0]; got != "Lời tôi viết." {
		t.Fatalf("kept = %q", got)
	}
}

// Typing something and taking it back must give the text the narration knows, also for a paragraph that a
// split cut in an unusual place.
func TestSaveTakenBackGivesTheOldSentences(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	odd(t, s, m.ID, cid, []Paragraph{cut(KindText, "A. B.", "C"), cut(KindText, "D.")})
	first := open(t, s, m.ID, cid)
	save := editorOf(first)
	save.Paragraphs[0].Text = "A. B. C x"
	changed := mustSave(t, s, m.ID, cid, save)
	back := editorOf(first)
	back.Base = changed.Version
	got := mustSave(t, s, m.ID, cid, back)
	if !reflect.DeepEqual(got.Paragraphs, first.Paragraphs) || got.Version != first.Version {
		t.Fatalf("paragraphs = %+v, want %+v", got.Paragraphs, first.Paragraphs)
	}
}

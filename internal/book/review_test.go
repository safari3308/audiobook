package book

import (
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Whatever is typed into a title line that is read aloud, the Chapter opens again with the two as one line.
func TestAReadAloudTitleOpensAsOneLine(t *testing.T) {
	words := []string{"Chương", "hai", "mới", "moi" + "\u0302\u0301", "[12]", "2.", ":", "-", "…", "\u00a0", "  ", "again", strings.Repeat("dài ", 30), "“Tên”", "\u00ad"}
	rng := rand.New(rand.NewPCG(3, 4))
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	saved := 0
	for round := range 400 {
		var typed []string
		for range 1 + rng.IntN(6) {
			typed = append(typed, words[rng.IntN(len(words))])
		}
		line := strings.Join(typed, " ")
		c := open(t, s, m.ID, cid)
		save := editorOf(c)
		save.Title, save.ReadAloud = line, true
		if round%2 == 1 {
			// The title is saved first without being read aloud, then switched on as it is.
			save.ReadAloud = false
			if c.HeadingTitle && strings.TrimSpace(line) != "" {
				named := mustSave(t, s, m.ID, cid, save)
				save = editorOf(named)
				save.ReadAloud, save.Title = true, named.Title
			} else {
				save.ReadAloud = true
			}
		}
		got, err := s.SaveText(m.ID, cid, save)
		if errors.Is(err, ErrInvalid) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		saved++
		if again := open(t, s, m.ID, cid); !again.HeadingTitle || !got.HeadingTitle {
			t.Fatalf("round %d: %q saved as title %q and heading %q", round, line, again.Title, again.Paragraphs[0].Text())
		}
	}
	if saved < 300 {
		t.Fatalf("only %d saves", saved)
	}
}

func TestUndoOfACursorSplitLeavesNoVersionThatWasNotThere(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	made, err := s.SplitAt(m.ID, cid, at(t, s, m.ID, cid, 2, 0))
	if err != nil {
		t.Fatal(err)
	}
	// The first half is changed and changed back, which keeps a Version of the shortened text.
	first := editorOf(open(t, s, m.ID, cid))
	changed := first
	changed.Paragraphs = []RawParagraph{{Kind: KindText, Text: "Khác."}}
	got := mustSave(t, s, m.ID, cid, changed)
	first.Base = got.Version
	mustSave(t, s, m.ID, cid, first)
	if err := s.UndoSplitAt(m.ID, made.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := s.Versions(m.ID, cid); err != nil || len(list) != 0 {
		t.Fatalf("versions = %+v %v", list, err)
	}
}

// The chapter file is replaced as a whole: when that cannot be done, the old one stays.
func TestUndoOfACursorSplitReplacesTheChapterAsAWhole(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	made, err := s.SplitAt(m.ID, cid, at(t, s, m.ID, cid, 2, 0))
	if err != nil {
		t.Fatal(err)
	}
	dir, err := s.bookDir(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, chapters)
	before := files(t, s, m.ID)
	if err := os.Chmod(folder, 0o500); err != nil { //nolint:gosec // a folder that takes no new file
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, dirPerm) })
	if err := s.UndoSplitAt(m.ID, made.ID); err == nil {
		t.Fatal("want an error")
	}
	for name, content := range files(t, s, m.ID) {
		if before[name] != content {
			t.Fatalf("%s changed", name)
		}
	}
}

func TestTypingAndTakingItBackKeepsTheIntroductionFollowing(t *testing.T) {
	s := newStore(t)
	m := introBook(t, s, "vi")
	cid := m.Chapters[0].ID
	written := editorOf(open(t, s, m.ID, cid))
	changed := written
	changed.Paragraphs = append([]RawParagraph{{Kind: KindText, Text: written.Paragraphs[0].Text + " x"}}, written.Paragraphs[1:]...)
	got := mustSave(t, s, m.ID, cid, changed)
	if !got.Edited {
		t.Fatal("want edited")
	}
	back := written
	back.Base = got.Version
	if got = mustSave(t, s, m.ID, cid, back); got.Edited {
		t.Fatal("taken back, it is not edited")
	}
	if m, err := s.Get(m.ID); err != nil || m.Chapters[0].Edited {
		t.Fatalf("manifest = %+v %v", m.Chapters[0], err)
	}
}

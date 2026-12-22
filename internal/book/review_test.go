package book

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestRestoringTheOldestVersionKeepsIt(t *testing.T) {
	s := newStore(t)
	pass := clock(s)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	for n := range maxVersions + 1 {
		write(t, s, m.ID, cid, fmt.Sprintf("Session %d.", n))
		pass(time.Hour)
	}
	list := versions(t, s, m.ID, cid)
	oldest, next := list[len(list)-1].N, list[len(list)-2].N
	now := open(t, s, m.ID, cid)
	if _, err := s.Restore(m.ID, cid, oldest, now.Version); err != nil {
		t.Fatal(err)
	}
	after := versions(t, s, m.ID, cid)
	if len(after) != maxVersions || after[len(after)-1].N != oldest {
		t.Fatalf("versions = %+v, want %d kept", after, oldest)
	}
	for _, v := range after {
		if v.N == next {
			t.Fatalf("the next oldest, %d, was not dropped in its place", next)
		}
	}
}

func TestUndoOfABulkSplitLeavesNoVersionThatWasNotThere(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	if _, err := s.SplitBulk(m.ID, []ChapterCuts{{Chapter: cid, Paragraphs: []int{2}}}, nil); err != nil {
		t.Fatal(err)
	}
	first := editorOf(open(t, s, m.ID, cid))
	changed := first
	changed.Paragraphs = []RawParagraph{{Kind: KindText, Text: "Khác."}}
	got := mustSave(t, s, m.ID, cid, changed)
	first.Base = got.Version
	mustSave(t, s, m.ID, cid, first)
	if len(versions(t, s, m.ID, cid)) == 0 {
		t.Fatal("want a Version of the shortened text")
	}
	if restored, skipped, err := s.UndoSplit(m.ID); err != nil || restored != 1 || skipped != 0 {
		t.Fatalf("undo = %d %d %v", restored, skipped, err)
	}
	if list := versions(t, s, m.ID, cid); len(list) != 0 {
		t.Fatalf("versions = %+v", list)
	}
}

func TestRestoringAnIntroductionFollowsTheBookDetailsAgain(t *testing.T) {
	s := newStore(t)
	pass := clock(s)
	nb := sample()
	nb.Introduction = true
	m, err := s.Create(nb)
	if err != nil {
		t.Fatal(err)
	}
	cid := m.Chapters[0].ID
	written := open(t, s, m.ID, cid)
	edited := write(t, s, m.ID, cid, "Lời tôi viết.")
	if !edited.Edited {
		t.Fatal("want edited")
	}
	pass(time.Hour)
	list := versions(t, s, m.ID, cid)
	back, err := s.Restore(m.ID, cid, list[len(list)-1].N, edited.Version)
	if err != nil {
		t.Fatal(err)
	}
	if back.Version != written.Version || back.Edited || open(t, s, m.ID, cid).Edited {
		t.Fatalf("restored = %+v", back)
	}
	// And putting the hand-written text back marks it again.
	again, err := s.Restore(m.ID, cid, versions(t, s, m.ID, cid)[0].N, back.Version)
	if err != nil || !again.Edited || !open(t, s, m.ID, cid).Edited {
		t.Fatalf("again = %+v %v", again, err)
	}
}

func TestASplitChapterSaysWhereItsTextCameFrom(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	made, err := s.SplitAt(m.ID, cid, at(t, s, m.ID, cid, 2, 0))
	if err != nil {
		t.Fatal(err)
	}
	if got := open(t, s, m.ID, made.ID); !got.UndoSplit || got.SplitFrom != cid {
		t.Fatalf("open = %+v", got)
	}
	if got := open(t, s, m.ID, cid); got.UndoSplit || got.SplitFrom != "" {
		t.Fatalf("first half = %+v", got)
	}
}

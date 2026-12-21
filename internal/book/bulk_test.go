package book

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func bulkBook(t *testing.T, s *Store) Manifest {
	t.Helper()
	m, err := s.Create(NewBook{Title: "B", Language: "vi", SourceFormat: "txt", SourceFileName: "b.txt", Chapters: []NewChapter{
		{Title: "Chương 1", Paragraphs: []RawParagraph{
			{KindHeading, "Chương 1: Đầu"}, {KindText, "Nội dung một."}, {KindHeading, "Chương 2: Hai"}, {KindText, "Nội dung hai."}, {KindText, "Chương 3: Ba"}, {KindText, "Nội dung ba."},
		}},
		{Title: "Chương 4", Paragraphs: []RawParagraph{{KindHeading, "Chương 4: Bốn"}, {KindText, "Chỉ một."}}},
		{Title: "Chương 5", Paragraphs: []RawParagraph{{KindHeading, "Chương 5: Năm"}, {KindText, "Hết chương 6"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestScan(t *testing.T) {
	s := newStore(t)
	m := bulkBook(t, s)
	got, err := s.Scan(m.ID, `^chương\s+(\d+)`)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != m.Chapters[0].ID || len(got[0].Matches) != 2 {
		t.Fatalf("scan = %+v", got)
	}
	a, b := got[0].Matches[0], got[0].Matches[1]
	if a.Paragraph != 2 || a.Number != 2 || a.Text != "Chương 2: Hai" || b.Paragraph != 4 || b.Number != 3 {
		t.Fatalf("matches = %+v", got[0].Matches)
	}
	// Without a capture group the first digits of the match are the number; text before it is ignored.
	got, _ = s.Scan(m.ID, `chương \d+`)
	if len(got) != 2 || got[1].Matches[0].Number != 6 {
		t.Fatalf("no-group scan = %+v", got)
	}
	for _, bad := range []string{"", "(", "a*", strings.Repeat("a", maxPatternLen+1)} {
		if _, err := s.Scan(m.ID, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("Scan(%q) = %v", bad, err)
		}
	}
	if _, err := s.Scan("aaaaaaaaaaaa", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestSplitBulkAndUndo(t *testing.T) {
	s := newStore(t)
	m := bulkBook(t, s)
	c1, c3 := m.Chapters[0].ID, m.Chapters[2].ID
	if s.HasUndo(m.ID) {
		t.Fatal("no snapshot yet")
	}
	// Audio of a chapter the split creates must vanish on undo; give the first chapter an audio file
	// that must stay.
	dir, _ := s.bookDir(m.ID)
	_ = os.MkdirAll(filepath.Join(dir, "audio"), dirPerm)
	keep := filepath.Join(dir, "audio", c1+"-00.m4a")
	_ = os.WriteFile(keep, []byte("a"), filePerm)

	// Chapter 3's only cut (paragraph 1) is a body paragraph that is also last: skipped.
	created, skipped, err := s.SplitBulk(m.ID, []ChapterCuts{{Chapter: c1, Paragraphs: []int{2, 4}}, {Chapter: c3, Paragraphs: []int{1}}})
	if err != nil || created != 2 || skipped != 1 {
		t.Fatalf("created %d skipped %d err %v", created, skipped, err)
	}
	got, _ := s.Get(m.ID)
	if len(got.Chapters) != 5 || got.Chapters[1].Title != "Chương 2: Hai" || got.Chapters[2].Title != "Chương 3: Ba" {
		t.Fatalf("chapters = %+v", got.Chapters)
	}
	if !s.HasUndo(m.ID) {
		t.Fatal("snapshot missing")
	}
	newID := got.Chapters[1].ID
	_ = os.WriteFile(filepath.Join(dir, "audio", newID+"-00.m4a"), []byte("b"), filePerm)

	// Invalid input changes nothing and keeps the existing snapshot.
	for _, bad := range [][]ChapterCuts{nil, {{Chapter: c1, Paragraphs: []int{0}}}, {{Chapter: "aaaaaaaaaaaa", Paragraphs: []int{1}}}, {{Chapter: c1, Paragraphs: []int{1}}, {Chapter: c1, Paragraphs: []int{1}}}, {{Chapter: c1}}} {
		if _, _, err := s.SplitBulk(m.ID, bad); !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrNotFound) {
			t.Errorf("SplitBulk(%+v) = %v", bad, err)
		}
	}
	if after, _ := s.Get(m.ID); len(after.Chapters) != 5 {
		t.Fatalf("invalid input changed the book: %d chapters", len(after.Chapters))
	}

	if err := s.UndoSplit(m.ID); err != nil {
		t.Fatal(err)
	}
	back, _ := s.Get(m.ID)
	if len(back.Chapters) != 3 || back.Chapters[0].ID != c1 {
		t.Fatalf("after undo = %+v", back.Chapters)
	}
	if _, c, _ := s.Chapter(m.ID, c1); len(c.Paragraphs) != 6 {
		t.Fatalf("chapter text not restored: %d paragraphs", len(c.Paragraphs))
	}
	for _, gone := range []string{filepath.Join(dir, chapters, newID+".json"), filepath.Join(dir, "audio", newID+"-00.m4a")} {
		if _, err := os.Stat(gone); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s must be removed: %v", gone, err)
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("surviving audio removed: %v", err)
	}
	if s.HasUndo(m.ID) {
		t.Fatal("snapshot must be used up")
	}
	if err := s.UndoSplit(m.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second undo = %v", err)
	}
}

func TestSplitBulkAllSkippedAndReplacedSnapshot(t *testing.T) {
	s := newStore(t)
	m := bulkBook(t, s)
	c3 := m.Chapters[2].ID
	// Only a skipped cut: counted, nothing created, and the book is unchanged.
	created, skipped, err := s.SplitBulk(m.ID, []ChapterCuts{{Chapter: c3, Paragraphs: []int{1}}})
	if err != nil || created != 0 || skipped != 1 {
		t.Fatalf("created %d skipped %d err %v", created, skipped, err)
	}
	if got, _ := s.Get(m.ID); len(got.Chapters) != 3 {
		t.Fatal("book changed")
	}
	// A later bulk split replaces the snapshot, so undo reverts only the latest one.
	c1 := m.Chapters[0].ID
	_, _, _ = s.SplitBulk(m.ID, []ChapterCuts{{Chapter: c1, Paragraphs: []int{2}}})
	mid, _ := s.Get(m.ID)
	_, _, _ = s.SplitBulk(m.ID, []ChapterCuts{{Chapter: mid.Chapters[1].ID, Paragraphs: []int{1}}})
	if err := s.UndoSplit(m.ID); err != nil {
		t.Fatal(err)
	}
	if back, _ := s.Get(m.ID); len(back.Chapters) != len(mid.Chapters) {
		t.Fatalf("undo went back %d chapters, want %d", len(back.Chapters), len(mid.Chapters))
	}
}

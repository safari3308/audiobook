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

	if r, sk, err := s.UndoSplit(m.ID); err != nil || r != 1 || sk != 0 {
		t.Fatalf("undo = %d %d %v", r, sk, err)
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
	if _, _, err := s.UndoSplit(m.ID); !errors.Is(err, ErrNotFound) {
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
	if _, _, err := s.UndoSplit(m.ID); err != nil {
		t.Fatal(err)
	}
	if back, _ := s.Get(m.ID); len(back.Chapters) != len(mid.Chapters) {
		t.Fatalf("undo went back %d chapters, want %d", len(back.Chapters), len(mid.Chapters))
	}
}

// Later structure changes must never leave the manifest pointing at a missing chapter.
func TestUndoSplitKeepsLaterChanges(t *testing.T) {
	s := newStore(t)
	m := bulkBook(t, s)
	c1, c2, c3 := m.Chapters[0].ID, m.Chapters[1].ID, m.Chapters[2].ID
	if _, _, err := s.SplitBulk(m.ID, []ChapterCuts{{Chapter: c1, Paragraphs: []int{2, 4}}}); err != nil {
		t.Fatal(err)
	}
	// c2 is merged into its successor c3 (c3's file is deleted), and c3's replacement is renamed.
	if err := s.MergeNext(m.ID, c2); err != nil {
		t.Fatal(err)
	}
	title := "Đổi tên"
	_, _ = s.UpdateChapter(m.ID, c2, &title, nil)
	if r, sk, err := s.UndoSplit(m.ID); err != nil || r != 1 || sk != 0 {
		t.Fatalf("undo = %d %d %v", r, sk, err)
	}
	got, _ := s.Get(m.ID)
	if len(got.Chapters) != 2 || got.Chapters[0].ID != c1 || got.Chapters[1].ID != c2 || got.Chapters[1].Title != title {
		t.Fatalf("chapters = %+v", got.Chapters)
	}
	if _, err := s.Stats(m.ID); err != nil {
		t.Fatalf("book must stay readable: %v", err)
	}
	_ = c3
}

func TestUndoSplitSkipsChangedChapters(t *testing.T) {
	s := newStore(t)
	m := bulkBook(t, s)
	c1 := m.Chapters[0].ID
	if _, _, err := s.SplitBulk(m.ID, []ChapterCuts{{Chapter: c1, Paragraphs: []int{2, 4}}}); err != nil {
		t.Fatal(err)
	}
	// The first created chapter is merged into the second: the split can no longer be reverted exactly.
	got, _ := s.Get(m.ID)
	if err := s.MergeNext(m.ID, got.Chapters[1].ID); err != nil {
		t.Fatal(err)
	}
	before, _ := s.Get(m.ID)
	if r, sk, err := s.UndoSplit(m.ID); !errors.Is(err, ErrInvalid) || r != 0 || sk != 1 {
		t.Fatalf("undo = %d %d %v", r, sk, err)
	}
	after, _ := s.Get(m.ID)
	if len(after.Chapters) != len(before.Chapters) {
		t.Fatal("a skipped undo must not change the chapters")
	}
	if s.HasUndo(m.ID) {
		t.Fatal("a useless snapshot must be dropped")
	}
}

func TestSingleSplitKeepsBulkSnapshot(t *testing.T) {
	s := newStore(t)
	m := bulkBook(t, s)
	c1 := m.Chapters[0].ID
	_, _, _ = s.SplitBulk(m.ID, []ChapterCuts{{Chapter: c1, Paragraphs: []int{2}}})
	after, _ := s.Get(m.ID)
	// A normal split of another chapter does not touch the snapshot.
	if _, _, err := s.SplitMany(m.ID, after.Chapters[1].ID, []int{1}); err != nil {
		t.Fatal(err)
	}
	if !s.HasUndo(m.ID) {
		t.Fatal("the bulk snapshot must survive a normal split")
	}
	if r, _, err := s.UndoSplit(m.ID); err != nil || r != 1 {
		t.Fatalf("undo = %d %v", r, err)
	}
}

func TestScanNumberFromOptionalGroup(t *testing.T) {
	s := newStore(t)
	m, err := s.Create(NewBook{Title: "B", Language: "en", SourceFormat: "txt", SourceFileName: "b.txt", Chapters: []NewChapter{
		{Title: "A", Paragraphs: []RawParagraph{{KindText, "Start."}, {KindText, "Chapter 5 begins"}, {KindText, "Chương 6 bắt đầu"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Scan(m.ID, `(?:Chương (\d+)|Chapter \d+)`)
	if err != nil || len(got) != 1 || len(got[0].Matches) != 2 || got[0].Matches[0].Number != 5 || got[0].Matches[1].Number != 6 {
		t.Fatalf("scan = %+v %v", got, err)
	}
}

func TestRemoveChapterFilesAlsoRemovesItsChunkCache(t *testing.T) {
	dir := t.TempDir()
	cid, other := "0123456789ab", "ba9876543210"
	for _, p := range []string{
		filepath.Join("chapters", cid+".json"), filepath.Join("audio", cid+"-01.m4a"), filepath.Join("cache", "tts", cid, "k.wav"),
		filepath.Join("cache", "tts", other, "k.wav"), filepath.Join("cache", "tts", "flat.wav"),
	} {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	removeChapterFiles(dir, cid)
	removeChapterFiles(dir, "../..") // an invalid id must touch nothing
	if _, err := os.Stat(filepath.Join(dir, "cache", "tts", cid)); !os.IsNotExist(err) {
		t.Fatal("the chapter's cache folder must go")
	}
	for _, p := range []string{filepath.Join("cache", "tts", other, "k.wav"), filepath.Join("cache", "tts", "flat.wav")} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Fatalf("%s must stay: %v", p, err)
		}
	}
}

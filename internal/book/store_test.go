package book

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func sample() NewBook {
	return NewBook{
		Title: " Dế Mèn ", Author: "Tô Hoài", Language: "vi", SourceFormat: "txt", SourceFileName: "de-men.txt",
		Cover: &Cover{Ext: ".png", Data: []byte("png")},
		Chapters: []NewChapter{
			{Title: "Một", Paragraphs: []RawParagraph{{KindHeading, "Chương một", nil}, {KindText, "Tôi đi học. Trời mưa.", nil}, {KindText, "Hết.", nil}}},
			{Title: "", Paragraphs: []RawParagraph{{KindText, "Chương hai bắt đầu.", nil}, {KindText, "  ", nil}}},
			{Title: "Rỗng", Paragraphs: []RawParagraph{{KindText, "   ", nil}}},
		},
	}
}

func mustCreate(t *testing.T, s *Store) Manifest {
	t.Helper()
	m, err := s.Create(sample())
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestCreateAndRead(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	if !ValidID(m.ID) || m.Title != "Dế Mèn" || m.Cover != "cover.png" {
		t.Fatalf("manifest = %+v", m)
	}
	if len(m.Chapters) != 2 {
		t.Fatalf("empty chapter must be dropped, got %d chapters", len(m.Chapters))
	}
	if m.Chapters[1].Title != "Chapter 2" {
		t.Fatalf("default title = %q", m.Chapters[1].Title)
	}

	meta, c, err := s.Chapter(m.ID, m.Chapters[0].ID)
	if err != nil || meta.Title != "Một" {
		t.Fatalf("Chapter: %v %+v", err, meta)
	}
	if len(c.Paragraphs) != 3 || c.Paragraphs[0].Kind != KindHeading || len(c.Paragraphs[1].Sentences) != 2 {
		t.Fatalf("paragraphs = %+v", c.Paragraphs)
	}
	// Sentence ids are chapter-wide positions.
	if !strings.HasSuffix(c.Paragraphs[1].Sentences[0].ID, "-1") || !strings.HasSuffix(c.Paragraphs[2].Sentences[0].ID, "-3") {
		t.Fatalf("ids = %+v", c.Paragraphs)
	}

	got, err := s.Get(m.ID)
	if err != nil || got.ID != m.ID {
		t.Fatalf("Get: %v", err)
	}
	cover, err := s.CoverPath(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(cover); string(data) != "png" {
		t.Fatalf("cover = %q", data)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(cover), "book.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("book.json should not exist on disk in SQLite mode, got err = %v", err)
	}
}

func TestCreateValidation(t *testing.T) {
	s := newStore(t)
	for name, nb := range map[string]NewBook{
		"no title":    {Chapters: []NewChapter{{Paragraphs: []RawParagraph{{KindText, "x", nil}}}}},
		"no chapters": {Title: "t"},
		"no text":     {Title: "t", Chapters: []NewChapter{{Paragraphs: []RawParagraph{{KindText, " ", nil}}}}},
	} {
		if _, err := s.Create(nb); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	entries, _ := os.ReadDir(s.dir)
	if len(entries) != 0 {
		t.Fatalf("failed creates must leave nothing behind, found %d entries", len(entries))
	}
}

func TestCreateIgnoresBadCover(t *testing.T) {
	s := newStore(t)
	nb := sample()
	nb.Cover = &Cover{Ext: ".exe", Data: []byte("x")}
	m, err := s.Create(nb)
	if err != nil || m.Cover != "" {
		t.Fatalf("cover = %q err = %v", m.Cover, err)
	}
	if _, err := s.CoverPath(m.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("CoverPath = %v", err)
	}
}

func TestListNewestFirstAndSkipsJunk(t *testing.T) {
	s := newStore(t)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { t0 = t0.Add(time.Hour); return t0 }
	a := mustCreate(t, s)
	b := mustCreate(t, s)
	_ = os.MkdirAll(filepath.Join(s.dir, "not-an-id"), 0o700)
	_ = os.MkdirAll(filepath.Join(s.dir, "aaaaaaaaaaaa"), 0o700) // valid id without a manifest
	_ = os.WriteFile(filepath.Join(s.dir, "file"), nil, 0o600)
	list, err := s.List()
	if err != nil || len(list) != 2 || list[0].ID != b.ID || list[1].ID != a.ID {
		t.Fatalf("List = %+v, %v", list, err)
	}
}

func TestIDValidationBlocksTraversal(t *testing.T) {
	s := newStore(t)
	for _, id := range []string{"../etc", "", "ABCDEF123456", "abc", "abcdefabcdef/.."} {
		if _, err := s.Get(id); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get(%q) = %v, want ErrNotFound", id, err)
		}
		if err := s.Delete(id); !errors.Is(err, ErrNotFound) {
			t.Errorf("Delete(%q) = %v", id, err)
		}
	}
	m := mustCreate(t, s)
	if _, _, err := s.Chapter(m.ID, "../../book"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("chapter traversal = %v", err)
	}
	if _, err := s.Get("aaaaaaaaaaaa"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown id = %v", err)
	}
}

func TestStats(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	stats, err := s.Stats(m.ID)
	if err != nil || len(stats) != 2 {
		t.Fatalf("Stats = %+v, %v", stats, err)
	}
	if stats[0].Paragraphs != 3 || stats[0].Characters == 0 {
		t.Fatalf("stats[0] = %+v", stats[0])
	}
	if _, err := s.Stats("aaaaaaaaaaaa"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestUpdateMetadata(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	got, err := s.UpdateMetadata(m.ID, "  New ", " Me ", "en")
	if err != nil || got.Title != "New" || got.Author != "Me" || got.Language != "en" {
		t.Fatalf("got %+v %v", got, err)
	}
	if _, err := s.UpdateMetadata(m.ID, " ", "", "en"); !errors.Is(err, ErrInvalid) {
		t.Fatal("empty title must fail")
	}
	if _, err := s.UpdateMetadata(m.ID, "t", "", "fr"); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad language must fail")
	}
	if _, err := s.UpdateMetadata("aaaaaaaaaaaa", "t", "", "en"); !errors.Is(err, ErrNotFound) {
		t.Fatal("unknown book must fail")
	}
}

func TestDelete(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	if err := s.Delete(m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(m.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("book still there")
	}
	if err := s.Delete(m.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete = %v", err)
	}
}

func TestUpdateChapter(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	title, ex := " Mới ", LeaveOut
	meta, err := s.UpdateChapter(m.ID, cid, &title, &ex)
	if err != nil || meta.Title != "Mới" || !meta.Excluded {
		t.Fatalf("%+v %v", meta, err)
	}
	if meta, err = s.UpdateChapter(m.ID, cid, nil, nil); err != nil || meta.Title != "Mới" {
		t.Fatalf("no-op update = %+v %v", meta, err)
	}
	blank := " "
	if _, err := s.UpdateChapter(m.ID, cid, &blank, nil); !errors.Is(err, ErrInvalid) {
		t.Fatal("blank title must fail")
	}
	if _, err := s.UpdateChapter(m.ID, "aaaaaaaaaaaa", &title, nil); !errors.Is(err, ErrNotFound) {
		t.Fatal("unknown chapter must fail")
	}
}

func TestMergeNext(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	first, second := m.Chapters[0].ID, m.Chapters[1].ID
	if err := s.MergeNext(m.ID, second); !errors.Is(err, ErrInvalid) {
		t.Fatalf("merging the last chapter = %v", err)
	}
	if err := s.MergeNext(m.ID, first); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(m.ID)
	if len(got.Chapters) != 1 || got.Chapters[0].ID != first {
		t.Fatalf("chapters = %+v", got.Chapters)
	}
	_, c, _ := s.Chapter(m.ID, first)
	if len(c.Paragraphs) != 4 {
		t.Fatalf("merged paragraphs = %d, want 4", len(c.Paragraphs))
	}
	if _, err := os.Stat(filepath.Join(s.dir, m.ID, "chapters", second+".json")); !os.IsNotExist(err) {
		t.Fatal("merged chapter file must be removed")
	}
	if err := s.MergeNext(m.ID, "aaaaaaaaaaaa"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestSplit(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	for _, bad := range []int{0, 3, -1, 99} {
		if _, err := s.Split(m.ID, cid, bad, ""); !errors.Is(err, ErrInvalid) {
			t.Errorf("Split at %d = %v", bad, err)
		}
	}
	ex := LeaveOut
	_, _ = s.UpdateChapter(m.ID, cid, nil, &ex)
	meta, err := s.Split(m.ID, cid, 2, "Hết rồi")
	if err != nil || meta.Title != "Hết rồi" || !meta.Excluded {
		t.Fatalf("meta = %+v %v", meta, err)
	}
	got, _ := s.Get(m.ID)
	if len(got.Chapters) != 3 || got.Chapters[1].ID != meta.ID {
		t.Fatalf("chapters = %+v", got.Chapters)
	}
	_, head, _ := s.Chapter(m.ID, cid)
	_, tail, _ := s.Chapter(m.ID, meta.ID)
	if len(head.Paragraphs) != 2 || len(tail.Paragraphs) != 1 {
		t.Fatalf("head %d tail %d", len(head.Paragraphs), len(tail.Paragraphs))
	}
	if !strings.HasSuffix(tail.Paragraphs[0].Sentences[0].ID, "-0") {
		t.Fatalf("tail ids must restart: %+v", tail.Paragraphs)
	}
	named, err := s.Split(m.ID, cid, 1, " Phần hai ")
	if err != nil || named.Title != "Phần hai" {
		t.Fatalf("named split = %+v %v", named, err)
	}
	if _, err := s.Split(m.ID, "aaaaaaaaaaaa", 1, ""); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestSplitTitleFromParagraph(t *testing.T) {
	s := newStore(t)
	m, err := s.Create(NewBook{Title: "B", Language: "vi", SourceFormat: "txt", SourceFileName: "b.txt", Chapters: []NewChapter{{Title: "A", Paragraphs: []RawParagraph{
		{KindText, "Mở đầu.", nil}, {KindHeading, "Chương 22: Toan Nghê", nil}, {KindText, "Nội dung.", nil}, {KindText, strings.Repeat("từ ", 60), nil}, {KindText, "Cuối.", nil},
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	cid := m.Chapters[0].ID
	// Heading: title is its text and it stays as the first paragraph.
	h, err := s.Split(m.ID, cid, 1, "")
	if err != nil || h.Title != "Chương 22: Toan Nghê" {
		t.Fatalf("heading split = %+v %v", h, err)
	}
	_, tail, _ := s.Chapter(m.ID, h.ID)
	if len(tail.Paragraphs) != 4 || tail.Paragraphs[0].Kind != KindHeading {
		t.Fatalf("heading must stay: %+v", tail.Paragraphs)
	}
	// Long body paragraph: truncated title, and the whole paragraph stays in the text.
	l, err := s.Split(m.ID, h.ID, 2, "")
	if err != nil || len([]rune(l.Title)) > maxSplitTitle+1 || !strings.HasSuffix(l.Title, "…") {
		t.Fatalf("long split = %+v %v", l, err)
	}
	_, tail, _ = s.Chapter(m.ID, l.ID)
	if len(tail.Paragraphs) != 2 || tail.Paragraphs[0].Kind != KindText || tail.Paragraphs[0].Text() != strings.TrimSpace(strings.Repeat("từ ", 60)) {
		t.Fatalf("long paragraph must stay complete: %+v", tail.Paragraphs)
	}
}

// bookText is every paragraph of the book in reading order.
func bookText(t *testing.T, s *Store, id string) []string {
	t.Helper()
	m, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, cm := range m.Chapters {
		_, c, err := s.Chapter(id, cm.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range c.Paragraphs {
			out = append(out, p.Text())
		}
	}
	return out
}

// Every way to split keeps every paragraph, and treats a body paragraph by its length in characters.
func TestSplitLosesNoText(t *testing.T) {
	// 80 and 81 characters, but far more bytes.
	short := strings.Repeat("ế", maxSplitTitle)
	long := strings.Repeat("ế", maxSplitTitle-1) + " ế"
	paras := []RawParagraph{{KindText, "Mở đầu.", nil}, {KindText, short, nil}, {KindText, long, nil}, {KindText, "Hết.", nil}}
	ways := map[string]func(s *Store, id, cid string) error{
		"Split": func(s *Store, id, cid string) error {
			for _, at := range []int{3, 2, 1} {
				if _, err := s.Split(id, cid, at, ""); err != nil {
					return err
				}
			}
			return nil
		},
		"SplitMany": func(s *Store, id, cid string) error {
			_, err := s.SplitMany(id, cid, []int{1, 2, 3})
			return err
		},
		"SplitBulk": func(s *Store, id, cid string) error {
			_, err := s.SplitBulk(id, []ChapterCuts{{Chapter: cid, Paragraphs: []int{1, 2, 3}}}, nil)
			return err
		},
	}
	for name, split := range ways {
		t.Run(name, func(t *testing.T) {
			s := newStore(t)
			m, err := s.Create(NewBook{Title: "B", Language: "vi", SourceFormat: "txt", SourceFileName: "b.txt", Chapters: []NewChapter{{Title: "A", Paragraphs: paras}}})
			if err != nil {
				t.Fatal(err)
			}
			before := bookText(t, s, m.ID)
			if err := split(s, m.ID, m.Chapters[0].ID); err != nil {
				t.Fatal(err)
			}
			if after := bookText(t, s, m.ID); !slices.Equal(after, before) {
				t.Fatalf("text changed:\n%q\n%q", before, after)
			}
			got, _ := s.Get(m.ID)
			want := []struct {
				title string
				kind  string
			}{{"A", KindText}, {short, KindHeading}, {strings.Repeat("ế", maxSplitTitle-1) + "…", KindText}, {"Hết.", KindHeading}}
			if len(got.Chapters) != len(want) {
				t.Fatalf("chapters = %+v", got.Chapters)
			}
			for i, w := range want {
				_, c, _ := s.Chapter(m.ID, got.Chapters[i].ID)
				if got.Chapters[i].Title != w.title || c.Paragraphs[0].Kind != w.kind {
					t.Errorf("chapter %d = %q opening with a %s, want %q and %s", i, got.Chapters[i].Title, c.Paragraphs[0].Kind, w.title, w.kind)
				}
			}
		})
	}
}

func TestSplitTitleCut(t *testing.T) {
	word := strings.Repeat("a", 9) + " " // 10 runes per word
	exact := strings.Repeat(word, 8) + "tail"
	if got := splitTitle(exact); got != strings.TrimSpace(strings.Repeat(word, 8))+"…" {
		t.Errorf("cut on space dropped a word: %q", got)
	}
	if got := splitTitle(strings.Repeat(word, 9)); len([]rune(got)) > maxSplitTitle+1 {
		t.Errorf("too long: %q", got)
	}
	if got := splitTitle(strings.Repeat(". ", 60)); got == "…" {
		t.Errorf("punctuation-only title collapsed to %q", got)
	}
	if got := splitTitle("  Ngắn   gọn "); got != "Ngắn gọn" {
		t.Errorf("short = %q", got)
	}
}

func TestSplitAtLastHeadingKeepsIt(t *testing.T) {
	s := newStore(t)
	m, err := s.Create(NewBook{Title: "B", Language: "vi", SourceFormat: "txt", SourceFileName: "b.txt", Chapters: []NewChapter{{Title: "A", Paragraphs: []RawParagraph{
		{KindText, "Một.", nil}, {KindHeading, "Chương cuối", nil},
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	meta, err := s.Split(m.ID, m.Chapters[0].ID, 1, "")
	if err != nil || meta.Title != "Chương cuối" {
		t.Fatalf("split = %+v %v", meta, err)
	}
	_, tail, _ := s.Chapter(m.ID, meta.ID)
	if len(tail.Paragraphs) != 1 || tail.Paragraphs[0].Kind != KindHeading {
		t.Fatalf("heading must stay: %+v", tail.Paragraphs)
	}
}

func TestEditAndDeleteParagraph(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	if err := s.EditParagraph(m.ID, cid, 1, "Một câu mới. Hai câu mới. Ba câu."); err != nil {
		t.Fatal(err)
	}
	_, c, _ := s.Chapter(m.ID, cid)
	if len(c.Paragraphs[1].Sentences) != 3 || !strings.HasSuffix(c.Paragraphs[2].Sentences[0].ID, "-4") {
		t.Fatalf("ids not recomputed: %+v", c.Paragraphs)
	}
	if err := s.EditParagraph(m.ID, cid, 0, "Tiêu đề mới. Hai"); err != nil {
		t.Fatal(err)
	}
	_, c, _ = s.Chapter(m.ID, cid)
	if c.Paragraphs[0].Kind != KindHeading || len(c.Paragraphs[0].Sentences) != 1 {
		t.Fatalf("heading must stay one sentence: %+v", c.Paragraphs[0])
	}
	if err := s.EditParagraph(m.ID, cid, 1, "  "); !errors.Is(err, ErrInvalid) {
		t.Fatal("empty text must fail")
	}
	if err := s.EditParagraph(m.ID, cid, 9, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatal("bad index must fail")
	}
	if err := s.EditParagraph(m.ID, "aaaaaaaaaaaa", 0, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatal("bad chapter must fail")
	}

	if err := s.DeleteParagraph(m.ID, cid, 2); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteParagraph(m.ID, cid, 9); !errors.Is(err, ErrNotFound) {
		t.Fatal("bad index must fail")
	}
	_ = s.DeleteParagraph(m.ID, cid, 1)
	if err := s.DeleteParagraph(m.ID, cid, 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("deleting the last paragraph = %v", err)
	}
	if err := s.DeleteParagraph(m.ID, "aaaaaaaaaaaa", 0); !errors.Is(err, ErrNotFound) {
		t.Fatal("bad chapter must fail")
	}
}

func TestParagraphText(t *testing.T) {
	p := Paragraph{Sentences: []Sentence{{Text: "A."}, {Text: "B."}}}
	if p.Text() != "A. B." {
		t.Fatal(p.Text())
	}
}

func TestNewStoreFailure(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	_ = os.WriteFile(file, nil, 0o600)
	if _, err := NewStore(filepath.Join(file, "sub")); err == nil {
		t.Fatal("expected error")
	}
}

func TestListAndStatsDoNotReadChapterContents(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	before := s.ChapterContentReads()
	if list, err := s.List(); err != nil || len(list) != 1 || list[0].ID != m.ID {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if stats, err := s.Stats(m.ID); err != nil || len(stats) != len(m.Chapters) {
		t.Fatalf("Stats = %+v, %v", stats, err)
	}
	if got := s.ChapterContentReads() - before; got != 0 {
		t.Fatalf("List/Stats read chapter_contents %d times, want 0", got)
	}
	// Reading a chapter does increment chapterContentReads.
	if _, err := s.ChapterContent(m.ID, m.Chapters[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := s.ChapterContentReads() - before; got != 1 {
		t.Fatalf("ChapterContent read count = %d, want 1", got)
	}
}

func TestSetVoiceAndDir(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	got, err := s.SetVoice(m.ID, " Hải Đăng ", 1.25)
	if err != nil || got.Voice != "Hải Đăng" || got.Speed != 1.25 {
		t.Fatalf("%+v %v", got, err)
	}
	for _, bad := range []float64{0.4, 1.6, 0} {
		if _, err := s.SetVoice(m.ID, "v", bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("speed %v = %v", bad, err)
		}
	}
	if _, err := s.SetVoice("aaaaaaaaaaaa", "v", 1); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	dir, err := s.Dir(m.ID)
	if err != nil || filepath.Base(dir) != m.ID {
		t.Fatalf("%q %v", dir, err)
	}
	if _, err := s.Dir("aaaaaaaaaaaa"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestSplitMany(t *testing.T) {
	s := newStore(t)
	paras := []RawParagraph{
		{KindText, "Mở đầu.", nil}, {KindHeading, "Chương 1", nil}, {KindText, "Một.", nil}, {KindHeading, "Chương 2", nil}, {KindText, "Hai.", nil},
		{KindText, "Ba.", nil}, {KindText, "Cuối.", nil},
	}
	m, err := s.Create(NewBook{Title: "B", Language: "vi", SourceFormat: "txt", SourceFileName: "b.txt", Chapters: []NewChapter{{Title: "A", Paragraphs: paras}, {Title: "Z", Paragraphs: []RawParagraph{{KindText, "Sau.", nil}}}}})
	if err != nil {
		t.Fatal(err)
	}
	cid := m.Chapters[0].ID
	for _, bad := range [][]int{nil, {0}, {7}, {-1, 2}} {
		if _, err := s.SplitMany(m.ID, cid, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("SplitMany(%v) = %v", bad, err)
		}
	}
	// Duplicates are ignored.
	created, err := s.SplitMany(m.ID, cid, []int{3, 1, 1})
	if err != nil || len(created) != 2 {
		t.Fatalf("created %+v err %v", created, err)
	}
	if created[0].Title != "Chương 1" || created[1].Title != "Chương 2" {
		t.Fatalf("titles = %+v", created)
	}
	got, _ := s.Get(m.ID)
	if len(got.Chapters) != 4 || got.Chapters[1].ID != created[0].ID || got.Chapters[2].ID != created[1].ID || got.Chapters[3].Title != "Z" {
		t.Fatalf("order = %+v", got.Chapters)
	}
	count := func(c string) int { _, ch, _ := s.Chapter(m.ID, c); return len(ch.Paragraphs) }
	if count(cid) != 1 || count(created[0].ID) != 2 || count(created[1].ID) != 4 {
		t.Fatalf("paragraph counts %d %d %d", count(cid), count(created[0].ID), count(created[1].ID))
	}
	if _, err := s.SplitMany(m.ID, "aaaaaaaaaaaa", []int{1}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestSetChoice(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	writes := 0
	s.now = func() time.Time { writes++; return clock.Add(time.Duration(writes) * time.Minute) }
	ids := []string{m.Chapters[0].ID, m.Chapters[1].ID}
	excluded := func() []bool {
		got, err := s.Get(m.ID)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]bool, len(got.Chapters))
		for i, c := range got.Chapters {
			out[i] = c.Excluded
		}
		return out
	}

	if err := s.SetChoice(m.ID, ids, LeaveOut); err != nil {
		t.Fatal(err)
	}
	if got := excluded(); !got[0] || !got[1] || writes != 1 {
		t.Fatalf("excluded = %v after %d writes, want both after one", got, writes)
	}
	if err := s.SetChoice(m.ID, ids, LeaveOut); err != nil || writes != 1 {
		t.Fatalf("an unchanged request must not write: %v, %d writes", err, writes)
	}
	if err := s.SetChoice(m.ID, []string{ids[0], "aaaaaaaaaaaa"}, Narrate); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown id = %v, want ErrInvalid", err)
	}
	if got := excluded(); !got[0] || writes != 1 {
		t.Fatalf("a refused request changed the book: %v, %d writes", got, writes)
	}
	if err := s.SetChoice(m.ID, ids[:1], Narrate); err != nil {
		t.Fatal(err)
	}
	if got := excluded(); got[0] || !got[1] {
		t.Fatalf("include = %v", got)
	}
	if err := s.SetChoice(m.ID, nil, LeaveOut); !errors.Is(err, ErrInvalid) {
		t.Fatalf("no ids = %v, want ErrInvalid", err)
	}
	if err := s.SetChoice("aaaaaaaaaaaa", ids, LeaveOut); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown book = %v, want ErrNotFound", err)
	}
}

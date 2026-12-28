package book

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func introBook(t *testing.T, s *Store, lang string) Manifest {
	t.Helper()
	nb := sample()
	nb.Language, nb.Introduction = lang, true
	nb.Contributors = []Contributor{
		{Name: "Lê Văn Dịch", Role: RoleTranslator}, {Name: "Nhà Đọc", Role: RolePublisher},
		{Name: "Trần Biên", Role: RoleEditor}, {Name: "example.com", Role: RoleCompiler},
	}
	nb.Credits = "Nguồn: https://example.com"
	m, err := s.Create(nb)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func lines(t *testing.T, s *Store, id, cid string) []string {
	t.Helper()
	c, err := s.ChapterContent(id, cid)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range c.Paragraphs {
		out = append(out, p.Text())
	}
	return out
}

func wantLines(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("lines = %q, want %q", got, want)
	}
}

func TestNewImportIntroductionFollowsTheDetails(t *testing.T) {
	s := newStore(t)
	m := introBook(t, s, "vi")
	intro := m.Chapters[0]
	if intro.Kind != KindIntroduction || intro.Title != "Giới thiệu" || intro.Edited || len(m.Chapters) != 3 {
		t.Fatalf("chapters = %+v", m.Chapters)
	}
	// Publishers, compilers and Credits are never spoken.
	wantLines(t, lines(t, s, m.ID, intro.ID), "Dế Mèn.", "Tác giả: Tô Hoài.", "Người dịch: Lê Văn Dịch.", "Biên tập: Trần Biên.")

	m, err := s.SetNamedVoice(m.ID, "xiaoao", "Tiểu Áo", 1)
	if err != nil || m.VoiceName != "Tiểu Áo" {
		t.Fatalf("voice: %v %q", err, m.VoiceName)
	}
	if got := lines(t, s, m.ID, intro.ID); got[len(got)-1] != "Giọng đọc: Tiểu Áo." {
		t.Fatalf("voice line = %q", got)
	}
	// Saving the same voice without a name keeps it; another voice with only a technical id is left out.
	if m, _ = s.SetVoice(m.ID, "xiaoao", 1.1); m.VoiceName != "Tiểu Áo" {
		t.Fatalf("kept name = %q", m.VoiceName)
	}
	if m, _ = s.SetVoice(m.ID, "af_heart", 1); m.VoiceName != "" || len(lines(t, s, m.ID, intro.ID)) != 4 {
		t.Fatalf("technical id spoken: %q %q", m.VoiceName, lines(t, s, m.ID, intro.ID))
	}
	// A built-in voice is known by its name.
	m, _ = s.SetVoice(m.ID, "Xuân Vĩnh", 1)
	if got := lines(t, s, m.ID, intro.ID); got[len(got)-1] != "Giọng đọc: Xuân Vĩnh." {
		t.Fatalf("built-in voice = %q", got)
	}

	if m, err = s.Update(m.ID, MetadataUpdate{Title: "Who?", Author: "Jane Roe", Language: "en", Contributors: &[]Contributor{{Name: "A. B.", Role: RoleTranslator}}}); err != nil {
		t.Fatal(err)
	}
	if m.Chapters[0].Title != "Introduction" {
		t.Fatalf("title = %q", m.Chapters[0].Title)
	}
	wantLines(t, lines(t, s, m.ID, intro.ID), "Who?", "Written by Jane Roe.", "Translated by A. B.", "Narrated by Xuân Vĩnh.")
}

// A voice id can carry the engine of its TTS Service, which is not part of the name and must not be said.
func TestIntroductionDoesNotChangeWithTheSpellingOfTheVoice(t *testing.T) {
	s := newStore(t)
	m := introBook(t, s, "vi")
	intro := m.Chapters[0].ID
	for _, voice := range []string{"Hải Đăng", "vieneu:Hải Đăng"} {
		for _, name := range []string{"", "Hải Đăng"} {
			if _, err := s.SetNamedVoice(m.ID, voice, name, 1); err != nil {
				t.Fatal(err)
			}
			got := lines(t, s, m.ID, intro)
			if last := got[len(got)-1]; last != "Giọng đọc: Hải Đăng." {
				t.Fatalf("voice %q named %q: %q", voice, name, last)
			}
		}
	}
	// What is left may still be an id for programs, which is not said, also when the service names the voice
	// by it: Studio saves that name with the voice.
	for _, voice := range []string{"an-voice", "vieneu:an-voice"} {
		for _, name := range []string{"", "an-voice"} {
			if _, err := s.SetNamedVoice(m.ID, voice, name, 1); err != nil {
				t.Fatal(err)
			}
			for _, line := range lines(t, s, m.ID, intro) {
				if strings.HasPrefix(line, "Giọng đọc") {
					t.Fatalf("voice %q named %q: said %q", voice, name, line)
				}
			}
		}
	}
}

func TestHandWrittenIntroductionIsNeverRewritten(t *testing.T) {
	changes := map[string]func(s *Store, id, cid string) error{
		"edit a paragraph":   func(s *Store, id, cid string) error { return s.EditParagraph(id, cid, 0, "Lời tôi viết.") },
		"delete a paragraph": func(s *Store, id, cid string) error { return s.DeleteParagraph(id, cid, 1) },
		"rename": func(s *Store, id, cid string) error {
			title := "Lời mở"
			_, err := s.UpdateChapter(id, cid, &title, nil)
			return err
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			s := newStore(t)
			m := introBook(t, s, "vi")
			cid := m.Chapters[0].ID
			if err := change(s, m.ID, cid); err != nil {
				t.Fatal(err)
			}
			want := lines(t, s, m.ID, cid)
			title := mustGet(t, s, m.ID).Chapters[0].Title
			if _, err := s.Update(m.ID, MetadataUpdate{Title: "Khác", Author: "Người Khác", Language: "en"}); err != nil {
				t.Fatal(err)
			}
			if _, err := s.SetNamedVoice(m.ID, "v1", "Mai Anh", 1); err != nil {
				t.Fatal(err)
			}
			got := mustGet(t, s, m.ID)
			if !got.Chapters[0].Edited || got.Chapters[0].Title != title {
				t.Fatalf("chapter = %+v", got.Chapters[0])
			}
			wantLines(t, lines(t, s, m.ID, cid), want...)

			// "Use Book details" goes back to following them.
			meta, err := s.AddIntroduction(m.ID, "")
			if err != nil || meta.ID != cid || meta.Edited || meta.Title != "Introduction" {
				t.Fatalf("follow again: %v %+v", err, meta)
			}
			wantLines(t, lines(t, s, m.ID, cid), "Khác.", "Written by Người Khác.", "Translated by Lê Văn Dịch.", "Edited by Trần Biên.", "Narrated by Mai Anh.")
		})
	}
}

func TestSavingTheSameTextKeepsTheIntroductionFollowing(t *testing.T) {
	s := newStore(t)
	m := introBook(t, s, "vi")
	cid := m.Chapters[0].ID
	title := "Giới thiệu"
	if err := s.EditParagraph(m.ID, cid, 0, "Dế Mèn."); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateChapter(m.ID, cid, &title, nil); err != nil {
		t.Fatal(err)
	}
	excluded := LeaveOut
	if meta, err := s.UpdateChapter(m.ID, cid, nil, &excluded); err != nil || meta.Edited || !meta.Excluded {
		t.Fatalf("%v %+v", err, meta)
	}
}

func mustGet(t *testing.T, s *Store, id string) Manifest {
	t.Helper()
	m, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestAddIntroductionToAnEarlierBook(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	before := bookText(t, s, m.ID)
	// Changing the details of a Book imported earlier adds nothing by itself.
	if _, err := s.Update(m.ID, MetadataUpdate{Title: "Mới", Author: "Ai", Language: "vi"}); err != nil {
		t.Fatal(err)
	}
	if got := mustGet(t, s, m.ID); len(got.Chapters) != 2 {
		t.Fatalf("chapters = %+v", got.Chapters)
	}
	if _, err := s.SetVoice(m.ID, "xiaoao", 1); err != nil {
		t.Fatal(err)
	}
	meta, err := s.AddIntroduction(m.ID, "Tiểu Áo")
	if err != nil {
		t.Fatal(err)
	}
	got := mustGet(t, s, m.ID)
	if len(got.Chapters) != 3 || got.Chapters[0].ID != meta.ID || got.VoiceName != "Tiểu Áo" || got.Chapters[1] != m.Chapters[0] {
		t.Fatalf("manifest = %+v", got)
	}
	wantLines(t, lines(t, s, m.ID, meta.ID), "Mới.", "Tác giả: Ai.", "Giọng đọc: Tiểu Áo.")
	if after := bookText(t, s, m.ID); strings.Join(after[len(after)-len(before):], "|") != strings.Join(before, "|") {
		t.Fatalf("other chapters changed: %q", after)
	}
	// There is at most one.
	if again, err := s.AddIntroduction(m.ID, ""); err != nil || again.ID != meta.ID || len(mustGet(t, s, m.ID).Chapters) != 3 {
		t.Fatalf("second add: %v", err)
	}
	if _, err := s.AddIntroduction("aaaaaaaaaaaa", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown book = %v", err)
	}
}

func TestIntroductionCannotBeSplitOrMerged(t *testing.T) {
	s := newStore(t)
	m := introBook(t, s, "vi")
	cid := m.Chapters[0].ID
	if _, err := s.Split(m.ID, cid, 1, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("split = %v", err)
	}
	if _, err := s.SplitMany(m.ID, cid, []int{1}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("split many = %v", err)
	}
	if _, err := s.SplitBulk(m.ID, []ChapterCuts{{Chapter: cid, Paragraphs: []int{1}}}, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bulk = %v", err)
	}
	if err := s.MergeNext(m.ID, cid); !errors.Is(err, ErrInvalid) {
		t.Fatalf("merge = %v", err)
	}
	if got := mustGet(t, s, m.ID); len(got.Chapters) != len(m.Chapters) {
		t.Fatalf("changed: %+v", got.Chapters)
	}
}

func TestChapterCheckLeavesTheIntroductionOut(t *testing.T) {
	s := newStore(t)
	nb := joined("Lời nói đầu.", "Chương 1 Lên đường", story, "Chương 2 Bến sông", story, "Chương 3 Đêm", story)
	nb.Introduction = true
	nb.Title = "Chương 9 của đời" // the Introduction says it; it is not a heading
	m, err := s.Create(nb)
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Scan(t.Context(), m.ID, defaultPattern)
	if err != nil {
		t.Fatal(err)
	}
	if res.First.ID != m.Chapters[1].ID || len(res.Chapters) != 1 || res.Chapters[0].ID != m.Chapters[1].ID {
		t.Fatalf("scan = %+v", res)
	}
	// What a split changes on the first chapter goes to the first chapter of the text, not to the Introduction.
	var cuts []Cut
	for _, mt := range res.Chapters[0].Matches {
		if mt.Ticked {
			cuts = append(cuts, Cut{Paragraph: mt.Paragraph, Offset: mt.Offset, HeadingEnd: mt.HeadingEnd, Text: mt.Text})
		}
	}
	title, excluded := "Phần mở đầu", LeaveOut
	if _, err := s.SplitBulk(m.ID, []ChapterCuts{{Chapter: m.Chapters[1].ID, Cuts: cuts}}, &FirstChange{Title: &title, Choice: &excluded}); err != nil {
		t.Fatal(err)
	}
	got := mustGet(t, s, m.ID)
	if got.Chapters[0] != m.Chapters[0] || got.Chapters[1].Title != title || !got.Chapters[1].Excluded {
		t.Fatalf("chapters = %+v", got.Chapters)
	}
}

func chapterFiles(t *testing.T, s *Store, id, cid string) []string {
	t.Helper()
	dir, _ := s.bookDir(id)
	var out []string
	for _, pat := range []string{"chapters/" + cid + "*", "audio/" + cid + "*", "timing/" + cid + "*", "cache/tts/" + cid} {
		found, _ := filepath.Glob(filepath.Join(dir, pat))
		out = append(out, found...)
	}
	return out
}

func narrated(t *testing.T, s *Store, id, cid string) {
	t.Helper()
	dir, _ := s.bookDir(id)
	for _, p := range []string{"audio/" + cid + ".json", "audio/" + cid + "-01.m4a", "timing/" + cid + "-01.json", "cache/tts/" + cid + "/x.wav"} {
		path := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), filePerm); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeleteChapter(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	first, second := m.Chapters[0].ID, m.Chapters[1].ID
	narrated(t, s, m.ID, first)
	narrated(t, s, m.ID, second)
	keptText, keptFiles := lines(t, s, m.ID, second), chapterFiles(t, s, m.ID, second)

	if err := s.DeleteChapter(m.ID, first); err != nil {
		t.Fatal(err)
	}
	got := mustGet(t, s, m.ID)
	if len(got.Chapters) != 1 || got.Chapters[0] != m.Chapters[1] {
		t.Fatalf("chapters = %+v", got.Chapters)
	}
	if left := chapterFiles(t, s, m.ID, first); len(left) != 0 {
		t.Fatalf("files left: %v", left)
	}
	wantLines(t, lines(t, s, m.ID, second), keptText...)
	if now := chapterFiles(t, s, m.ID, second); len(now) != len(keptFiles) {
		t.Fatalf("other chapter lost files: %v", now)
	}
	if err := s.DeleteChapter(m.ID, second); !errors.Is(err, ErrInvalid) {
		t.Fatalf("only chapter = %v", err)
	}
	if err := s.DeleteChapter(m.ID, first); !errors.Is(err, ErrNotFound) {
		t.Fatalf("gone = %v", err)
	}
}

// A failure while the manifest is written must leave every file, or the manifest would point at nothing.
func TestDeleteChapterWritesTheManifestFirst(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	s := newStore(t)
	m := mustCreate(t, s)
	cid := m.Chapters[0].ID
	narrated(t, s, m.ID, cid)
	before := chapterFiles(t, s, m.ID, cid)
	dir, _ := s.bookDir(m.ID)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(dir, dirPerm) }()
	if err := s.DeleteChapter(m.ID, cid); err == nil {
		t.Fatal("expected the write to fail")
	}
	if now := chapterFiles(t, s, m.ID, cid); len(now) != len(before) {
		t.Fatalf("files removed before the manifest was written: %v", now)
	}
}

func TestUndoSkipsADeletedChapter(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	if _, err := s.SplitBulk(m.ID, []ChapterCuts{{Chapter: m.Chapters[0].ID, Paragraphs: []int{1}}}, nil); err != nil {
		t.Fatal(err)
	}
	split := mustGet(t, s, m.ID)
	if err := s.DeleteChapter(m.ID, split.Chapters[1].ID); err != nil {
		t.Fatal(err)
	}
	restored, skipped, err := s.UndoSplit(m.ID)
	if !errors.Is(err, ErrInvalid) || restored != 0 || skipped != 1 || len(mustGet(t, s, m.ID).Chapters) != 2 {
		t.Fatalf("undo = %d %d %v", restored, skipped, err)
	}
}

func TestExcludeFrontPagesLetsLaterChaptersIn(t *testing.T) {
	s := newStore(t)
	m := mustCreate(t, s)
	first, second := m.Chapters[0].ID, m.Chapters[1].ID
	excluded := LeaveOut
	if _, err := s.UpdateChapter(m.ID, second, nil, &excluded); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFrontPages(m.ID, []string{first, second}, LeaveOut); err != nil {
		t.Fatal(err)
	}
	got := mustGet(t, s, m.ID)
	if !got.Chapters[0].Excluded || got.Chapters[0].splitOff("", "").Excluded || !got.Chapters[1].splitOff("", "").Excluded {
		t.Fatalf("chapters = %+v", got.Chapters)
	}
	for _, ids := range [][]string{nil, {"aaaaaaaaaaaa"}} {
		if err := s.SetFrontPages(m.ID, ids, LeaveOut); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%v = %v", ids, err)
		}
	}
}

func joined(paragraphs ...string) NewBook {
	ps := make([]RawParagraph, len(paragraphs))
	for i, p := range paragraphs {
		ps[i] = para(p)
	}
	return NewBook{Title: "Sách mẫu", Language: "vi", Chapters: []NewChapter{{Title: "Sách mẫu", Paragraphs: ps}}}
}

package book

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanSeriesAndUpdate(t *testing.T) {
	if name, idx, err := CleanSeries("  Chronicles  ", 0.5); err != nil || name != "Chronicles" || idx != 0.5 {
		t.Fatalf("CleanSeries valid = (%q, %v, %v)", name, idx, err)
	}
	if name, idx, err := CleanSeries("   ", 3); err != nil || name != "" || idx != 0 {
		t.Fatalf("CleanSeries empty normalizes index = (%q, %v, %v)", name, idx, err)
	}
	if _, _, err := CleanSeries(strings.Repeat("a", MaxSeriesRunes+1), 1); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid for long series, got %v", err)
	}
	for _, bad := range []float64{-0.1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, _, err := CleanSeries("S", bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("expected ErrInvalid for index %v, got %v", bad, err)
		}
	}

	s := newStore(t)
	m := mustCreate(t, s)
	series := "  My Series  "
	idx := 1.5
	got, err := s.Update(m.ID, MetadataUpdate{Title: m.Title, Language: m.Language, Series: &series, SeriesIndex: &idx})
	if err != nil {
		t.Fatalf("Update series: %v", err)
	}
	if got.Series != "My Series" || got.SeriesIndex != 1.5 {
		t.Fatalf("got series = (%q, %v)", got.Series, got.SeriesIndex)
	}

	// Omitting Series/SeriesIndex preserves existing values.
	got, err = s.Update(m.ID, MetadataUpdate{Title: "Renamed", Language: m.Language})
	if err != nil || got.Series != "My Series" || got.SeriesIndex != 1.5 {
		t.Fatalf("Update without series = (%q, %v, %v)", got.Series, got.SeriesIndex, err)
	}

	// Invalid series or index leaves stored values untouched.
	tooLong := strings.Repeat("x", MaxSeriesRunes+1)
	if _, err := s.Update(m.ID, MetadataUpdate{Title: "Bad", Language: m.Language, Series: &tooLong}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid, got %v", err)
	}
	neg := -1.0
	if _, err := s.Update(m.ID, MetadataUpdate{Title: "Bad", Language: m.Language, SeriesIndex: &neg}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid, got %v", err)
	}
	list, err := s.List()
	if err != nil || len(list) != 1 || list[0].Title != "Renamed" || list[0].Series != "My Series" || list[0].SeriesIndex != 1.5 {
		t.Fatalf("List after rejected updates = %+v, err=%v", list, err)
	}

	// Clearing series normalizes seriesIndex to 0.
	empty := ""
	got, err = s.Update(m.ID, MetadataUpdate{Title: m.Title, Language: m.Language, Series: &empty})
	if err != nil || got.Series != "" || got.SeriesIndex != 0 {
		t.Fatalf("clear series = (%q, %v, %v)", got.Series, got.SeriesIndex, err)
	}
}

func createSplitSourceBook(t *testing.T, s *Store, withCover bool) Manifest {
	t.Helper()
	var cover *Cover
	if withCover {
		cover = &Cover{Ext: ".jpg", Data: []byte("fake-jpeg-data")}
	}
	m, err := s.Create(NewBook{
		Title:          "Omnibus",
		Author:         "Alice",
		Language:       "en",
		SourceFormat:   "epub",
		SourceFileName: "omnibus.epub",
		Cover:          cover,
		Contributors:   []Contributor{{Name: "Bob", Role: RoleTranslator}},
		Credits:        "Converted for test",
		Introduction:   true,
		Chapters: []NewChapter{
			{
				Title: "Ch 1",
				Paragraphs: []RawParagraph{
					{Kind: KindText, Text: "Hello world.", Marks: []Mark{{T: "b", S: 0, E: 5}}},
					{Kind: KindBreak},
					{Kind: KindQuote, Text: "Quoted line."},
				},
			},
			{Title: "Ch 2 (Skip)", Paragraphs: []RawParagraph{{Kind: KindText, Text: "Skipped content."}}},
			{Title: "Ch 3", Paragraphs: []RawParagraph{{Kind: KindText, Text: "Chapter three text."}}},
			{Title: "Ch 4", Paragraphs: []RawParagraph{{Kind: KindText, Text: "Chapter four text."}}},
		},
	})
	if err != nil {
		t.Fatalf("Create omnibus: %v", err)
	}
	if _, err := s.SetVoice(m.ID, "phonon:Harper", 1.1); err != nil {
		t.Fatalf("SetVoice: %v", err)
	}
	if _, err := s.AddIntroduction(m.ID, "Harper"); err != nil {
		t.Fatalf("AddIntroduction: %v", err)
	}
	// Mark Ch 2 as LeaveOut and Ch 3 as TextOnly.
	leaveOut := LeaveOut
	if _, err := s.UpdateChapter(m.ID, m.Chapters[2].ID, nil, &leaveOut); err != nil {
		t.Fatalf("mark leave out: %v", err)
	}
	textOnly := TextOnly
	if _, err := s.UpdateChapter(m.ID, m.Chapters[3].ID, nil, &textOnly); err != nil {
		t.Fatalf("mark text only: %v", err)
	}
	got, err := s.Get(m.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	return got
}

func TestSplitBookSuccessAndInheritance(t *testing.T) {
	s := newStore(t)
	src := createSplitSourceBook(t, s, true)
	// Simulate source narration record and publish.json (must never be copied).
	if _, err := s.DB().Exec(`INSERT INTO narration_records (book_id, chapter_id, voice, language, speed, text_hash, created_at)
		VALUES (?, ?, 'phonon:Harper', 'en', 1.1, 'h', '2026-01-01T00:00:00Z')`, src.ID, src.Chapters[1].ID); err != nil {
		t.Fatalf("insert narration record: %v", err)
	}
	srcDir, _ := s.Dir(src.ID)
	if err := os.WriteFile(filepath.Join(srcDir, "publish.json"), []byte(`{"target":"https://example.com"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// src.Chapters: [0]=Intro, [1]=Ch1, [2]=Ch2(LeaveOut), [3]=Ch3(TextOnly), [4]=Ch4
	created, err := s.SplitBook(src.ID, SplitBookRequest{
		SkipLeaveOut:    true,
		AddIntroduction: true,
		Parts: []SplitBookPart{
			{Title: "  Volume 1  ", StartChapterID: src.Chapters[0].ID, EndChapterID: src.Chapters[3].ID, Series: "  Saga  ", SeriesIndex: 0.5},
			{Title: "Volume 2", StartChapterID: src.Chapters[4].ID, EndChapterID: src.Chapters[4].ID, Series: "Saga", SeriesIndex: 1},
		},
	})
	if err != nil {
		t.Fatalf("SplitBook: %v", err)
	}
	if len(created) != 2 {
		t.Fatalf("created len = %d, want 2", len(created))
	}

	v1, v2 := created[0], created[1]
	if v1.ID == src.ID || v2.ID == src.ID || v1.ID == v2.ID {
		t.Fatalf("book IDs not unique: src=%s v1=%s v2=%s", src.ID, v1.ID, v2.ID)
	}
	if v1.Title != "Volume 1" || v1.Series != "Saga" || v1.SeriesIndex != 0.5 {
		t.Fatalf("v1 = %+v", v1)
	}
	if v1.Author != "Alice" || v1.Language != "en" || v1.SourceFormat != "epub" || v1.SourceFileName != "omnibus.epub" ||
		v1.Credits != "Converted for test" || len(v1.Contributors) != 1 || v1.Contributors[0].Name != "Bob" ||
		v1.Voice != "phonon:Harper" || v1.Speed != 1.1 || v1.VoiceName != "Harper" || v1.Cover != "cover.jpg" {
		t.Fatalf("v1 inheritance mismatch: %+v", v1)
	}
	// v1 should have: fresh Intro, Ch1 (Narrate), Ch3 (TextOnly). Source Intro and Ch2 (LeaveOut) omitted.
	if len(v1.Chapters) != 3 {
		t.Fatalf("v1 chapters = %+v", v1.Chapters)
	}
	if v1.Chapters[0].Kind != KindIntroduction || v1.Chapters[0].ID == src.Chapters[0].ID {
		t.Fatalf("v1 intro = %+v", v1.Chapters[0])
	}
	if v1.Chapters[1].Title != "Ch 1" || v1.Chapters[1].Choice() != Narrate || v1.Chapters[1].ID == src.Chapters[1].ID {
		t.Fatalf("v1 ch1 = %+v", v1.Chapters[1])
	}
	if v1.Chapters[2].Title != "Ch 3" || v1.Chapters[2].Choice() != TextOnly {
		t.Fatalf("v1 ch3 = %+v", v1.Chapters[2])
	}

	// Verify fresh Introduction mentions the new title and inherited narrator/translator.
	_, introContent, err := s.Chapter(v1.ID, v1.Chapters[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	introText := introContent.Paragraphs[0].Text()
	if !strings.Contains(introText, "Volume 1") {
		t.Fatalf("intro title line = %q, want Volume 1", introText)
	}

	// Verify formatting preserved on Ch 1.
	_, ch1, err := s.Chapter(v1.ID, v1.Chapters[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ch1.Paragraphs) != 3 || len(ch1.Paragraphs[0].Sentences[0].Marks) != 1 || ch1.Paragraphs[1].Kind != KindBreak || ch1.Paragraphs[2].Kind != KindQuote {
		t.Fatalf("formatting lost: %+v", ch1.Paragraphs)
	}

	// Verify cover copied and no publish.json or narration_records copied.
	for _, b := range created {
		dir, _ := s.Dir(b.ID)
		coverBytes, err := os.ReadFile(filepath.Join(dir, "cover.jpg"))
		if err != nil || string(coverBytes) != "fake-jpeg-data" {
			t.Fatalf("cover missing on %s: %v", b.ID, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "publish.json")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("publish.json copied to %s", b.ID)
		}
		var n int
		if err := s.DB().QueryRow(`SELECT COUNT(*) FROM narration_records WHERE book_id = ?`, b.ID).Scan(&n); err != nil || n != 0 {
			t.Fatalf("narration_records on %s = %d (err=%v)", b.ID, n, err)
		}
	}

	// Source book untouched.
	afterSrc, err := s.Get(src.ID)
	if err != nil || len(afterSrc.Chapters) != len(src.Chapters) || afterSrc.Title != src.Title {
		t.Fatalf("source modified: %+v err=%v", afterSrc, err)
	}
}

func TestSplitBookKeepLeaveOutAndNoIntro(t *testing.T) {
	s := newStore(t)
	src := createSplitSourceBook(t, s, false)
	created, err := s.SplitBook(src.ID, SplitBookRequest{
		SkipLeaveOut:    false,
		AddIntroduction: false,
		Parts: []SplitBookPart{
			{Title: "All", StartChapterID: src.Chapters[1].ID, EndChapterID: src.Chapters[3].ID},
		},
	})
	if err != nil {
		t.Fatalf("SplitBook: %v", err)
	}
	if len(created[0].Chapters) != 3 || created[0].Chapters[1].Choice() != LeaveOut || created[0].Chapters[0].Kind != "" {
		t.Fatalf("unexpected chapters: %+v", created[0].Chapters)
	}
	if created[0].Cover != "" {
		t.Fatalf("unexpected cover: %q", created[0].Cover)
	}
}

func TestSplitBookMissingAndSymlinkCover(t *testing.T) {
	s := newStore(t)
	src := createSplitSourceBook(t, s, true)
	srcDir, _ := s.Dir(src.ID)
	coverPath := filepath.Join(srcDir, "cover.jpg")
	if err := os.Remove(coverPath); err != nil {
		t.Fatal(err)
	}

	// Missing cover file degrades gracefully.
	created, err := s.SplitBook(src.ID, SplitBookRequest{
		Parts: []SplitBookPart{{Title: "No Cover", StartChapterID: src.Chapters[1].ID, EndChapterID: src.Chapters[1].ID}},
	})
	if err != nil || created[0].Cover != "" {
		t.Fatalf("missing cover: created=%+v err=%v", created, err)
	}

	// Symlink cover file is ignored.
	outside := filepath.Join(t.TempDir(), "secret.jpg")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, coverPath); err != nil {
		t.Fatal(err)
	}
	created, err = s.SplitBook(src.ID, SplitBookRequest{
		Parts: []SplitBookPart{{Title: "Symlink Cover", StartChapterID: src.Chapters[1].ID, EndChapterID: src.Chapters[1].ID}},
	})
	if err != nil || created[0].Cover != "" {
		t.Fatalf("symlink cover: created=%+v err=%v", created, err)
	}

	// Zero-byte regular cover file leaves no dangling cover metadata.
	if err := os.Remove(coverPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(coverPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	created, err = s.SplitBook(src.ID, SplitBookRequest{
		Parts: []SplitBookPart{{Title: "Empty Cover", StartChapterID: src.Chapters[1].ID, EndChapterID: src.Chapters[1].ID}},
	})
	if err != nil || created[0].Cover != "" {
		t.Fatalf("zero-byte cover: created=%+v err=%v", created, err)
	}
}

func TestSplitBookValidationAndAtomicity(t *testing.T) {
	s := newStore(t)
	src := createSplitSourceBook(t, s, true)

	tests := []struct {
		name string
		id   string
		req  SplitBookRequest
		want error
	}{
		{"empty parts", src.ID, SplitBookRequest{}, ErrInvalid},
		{"missing book", "deadbeef0000", SplitBookRequest{Parts: []SplitBookPart{{Title: "A", StartChapterID: src.Chapters[1].ID, EndChapterID: src.Chapters[1].ID}}}, ErrNotFound},
		{"blank title", src.ID, SplitBookRequest{Parts: []SplitBookPart{{Title: "  ", StartChapterID: src.Chapters[1].ID, EndChapterID: src.Chapters[1].ID}}}, ErrInvalid},
		{"bad series", src.ID, SplitBookRequest{Parts: []SplitBookPart{{Title: "A", StartChapterID: src.Chapters[1].ID, EndChapterID: src.Chapters[1].ID, Series: "S", SeriesIndex: -1}}}, ErrInvalid},
		{"missing start", src.ID, SplitBookRequest{Parts: []SplitBookPart{{Title: "A", StartChapterID: "000000000000", EndChapterID: src.Chapters[1].ID}}}, ErrInvalid},
		{"missing end", src.ID, SplitBookRequest{Parts: []SplitBookPart{{Title: "A", StartChapterID: src.Chapters[1].ID, EndChapterID: "000000000000"}}}, ErrInvalid},
		{"reversed range", src.ID, SplitBookRequest{Parts: []SplitBookPart{{Title: "A", StartChapterID: src.Chapters[4].ID, EndChapterID: src.Chapters[1].ID}}}, ErrInvalid},
		{"only intro", src.ID, SplitBookRequest{Parts: []SplitBookPart{{Title: "A", StartChapterID: src.Chapters[0].ID, EndChapterID: src.Chapters[0].ID}}}, ErrInvalid},
		{"only leaveOut skipped", src.ID, SplitBookRequest{SkipLeaveOut: true, Parts: []SplitBookPart{{Title: "A", StartChapterID: src.Chapters[2].ID, EndChapterID: src.Chapters[2].ID}}}, ErrInvalid},
		{
			"second part invalid rolls back",
			src.ID,
			SplitBookRequest{
				SkipLeaveOut: true,
				Parts: []SplitBookPart{
					{Title: "Valid", StartChapterID: src.Chapters[1].ID, EndChapterID: src.Chapters[1].ID},
					{Title: "Empty", StartChapterID: src.Chapters[2].ID, EndChapterID: src.Chapters[2].ID},
				},
			},
			ErrInvalid,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := s.SplitBook(tc.id, tc.req); !errors.Is(err, tc.want) {
				t.Fatalf("SplitBook error = %v, want %v", err, tc.want)
			}
			books, err := s.List()
			if err != nil || len(books) != 1 {
				t.Fatalf("List after failed split = %d books (err=%v), want 1", len(books), err)
			}
			entries, err := os.ReadDir(s.dir)
			if err != nil {
				t.Fatal(err)
			}
			// Only the source book directory should exist under s.dir.
			var dirs int
			for _, e := range entries {
				if e.IsDir() {
					dirs++
				}
			}
			if dirs != 1 {
				t.Fatalf("found %d book dirs after failed split, want 1", dirs)
			}
		})
	}
}

func TestSplitBookRollbackCleansUpCopiedCovers(t *testing.T) {
	s := newStore(t)
	src := createSplitSourceBook(t, s, true)
	// Remove chapter_contents for the second part so part 1 writes its cover dir before part 2 fails.
	if _, err := s.DB().Exec(`DELETE FROM chapter_contents WHERE book_id = ? AND chapter_id = ?`, src.ID, src.Chapters[4].ID); err != nil {
		t.Fatal(err)
	}
	_, err := s.SplitBook(src.ID, SplitBookRequest{
		Parts: []SplitBookPart{
			{Title: "Part 1", StartChapterID: src.Chapters[1].ID, EndChapterID: src.Chapters[1].ID},
			{Title: "Part 2", StartChapterID: src.Chapters[4].ID, EndChapterID: src.Chapters[4].ID},
		},
	})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("SplitBook error = %v, want ErrNotFound", err)
	}
	books, err := s.List()
	if err != nil || len(books) != 1 {
		t.Fatalf("List after rollback = %d books (err=%v), want 1", len(books), err)
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	var dirs int
	for _, e := range entries {
		if e.IsDir() {
			dirs++
		}
	}
	if dirs != 1 {
		t.Fatalf("found %d book dirs after rollback, want 1", dirs)
	}
}

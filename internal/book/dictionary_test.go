package book

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/safari3308/audiobook/internal/text"
)

func TestBookAndStudioDictionaries(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	m, err := s.Create(NewBook{
		Title:    "Dict Book",
		Language: "vi",
		Chapters: []NewChapter{{Title: "Ch 1", Paragraphs: []RawParagraph{{Kind: KindText, Text: "Xin chào thế giới."}}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Default allowEnglish is true, empty word list.
	bd, err := s.BookDictionary(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !bd.AllowEnglish || len(bd.Words) != 0 {
		t.Fatalf("initial BookDictionary = %+v, want allowEnglish=true words=[]", bd)
	}

	// Add words (case/NFC/whitespace normalized, idempotent).
	bd, err = s.AddBookDictionaryWord(m.ID, "  Kaelor  ")
	if err != nil {
		t.Fatal(err)
	}
	bd, err = s.AddBookDictionaryWord(m.ID, "kaelor")
	if err != nil {
		t.Fatal(err)
	}
	bd, err = s.AddBookDictionaryWord(m.ID, "Aethel")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(bd.Words, []string{"aethel", "kaelor"}) {
		t.Fatalf("BookDictionary words = %v, want [aethel kaelor]", bd.Words)
	}

	// Toggle allowEnglish off and back on.
	bd, err = s.SetAllowEnglish(m.ID, false)
	if err != nil || bd.AllowEnglish {
		t.Fatalf("SetAllowEnglish(false) = %+v, err=%v", bd, err)
	}
	bd, err = s.RemoveBookDictionaryWord(m.ID, "Kaelor")
	if err != nil || !slices.Equal(bd.Words, []string{"aethel"}) || bd.AllowEnglish {
		t.Fatalf("after remove = %+v, err=%v", bd, err)
	}

	// Studio Dictionary CRUD.
	sd, err := s.StudioDictionary()
	if err != nil || len(sd) != 0 {
		t.Fatalf("initial StudioDictionary = %v, err=%v", sd, err)
	}
	sd, err = s.AddStudioDictionaryWord("Vocadock")
	if err != nil {
		t.Fatal(err)
	}
	sd, err = s.AddStudioDictionaryWord("vocadock")
	if err != nil || !slices.Equal(sd, []string{"vocadock"}) {
		t.Fatalf("StudioDictionary after idempotent add = %v, err=%v", sd, err)
	}
	sd, err = s.RemoveStudioDictionaryWord("VOCADOCK")
	if err != nil || len(sd) != 0 {
		t.Fatalf("StudioDictionary after remove = %v, err=%v", sd, err)
	}

	// Validation and missing-book errors.
	if _, err := s.AddBookDictionaryWord(m.ID, "   "); !errors.Is(err, ErrInvalid) {
		t.Errorf("empty word err = %v, want ErrInvalid", err)
	}
	if _, err := s.AddBookDictionaryWord(m.ID, strings.Repeat("a", MaxDictWordRunes+1)); !errors.Is(err, ErrInvalid) {
		t.Errorf("too-long word err = %v, want ErrInvalid", err)
	}
	if _, err := s.BookDictionary("bad"); !errors.Is(err, ErrNotFound) {
		t.Errorf("bad id err = %v, want ErrNotFound", err)
	}
	if _, err := s.BookDictionary("000000000000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing book err = %v, want ErrNotFound", err)
	}
	if _, err := s.SetAllowEnglish("000000000000", true); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetAllowEnglish missing book err = %v, want ErrNotFound", err)
	}
	if _, err := s.AddBookDictionaryWord("000000000000", "foo"); !errors.Is(err, ErrNotFound) {
		t.Errorf("AddBookDictionaryWord missing book err = %v, want ErrNotFound", err)
	}
	if _, err := s.RemoveBookDictionaryWord("000000000000", "foo"); !errors.Is(err, ErrNotFound) {
		t.Errorf("RemoveBookDictionaryWord missing book err = %v, want ErrNotFound", err)
	}
	if _, err := s.RemoveBookDictionaryWord(m.ID, " "); !errors.Is(err, ErrInvalid) {
		t.Errorf("RemoveBookDictionaryWord empty err = %v, want ErrInvalid", err)
	}
	if _, err := s.AddStudioDictionaryWord(""); !errors.Is(err, ErrInvalid) {
		t.Errorf("AddStudioDictionaryWord empty err = %v, want ErrInvalid", err)
	}
	if _, err := s.RemoveStudioDictionaryWord(""); !errors.Is(err, ErrInvalid) {
		t.Errorf("RemoveStudioDictionaryWord empty err = %v, want ErrInvalid", err)
	}
}

func TestApplySpellReplacementsPreservesMarksAndVersion(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	// "😀 teh recieve book" -> bold on "teh" (rune 2..5), italic on "book" (rune 14..18)
	rawText := "😀 teh recieve book"
	m, err := s.Create(NewBook{
		Title:    "Spell Apply",
		Language: "en",
		Chapters: []NewChapter{{
			Title: "Ch 1",
			Paragraphs: []RawParagraph{
				{
					Kind: KindText,
					Text: rawText,
					Marks: []Mark{
						{T: text.MarkBold, S: 2, E: 5},
						{T: text.MarkItalic, S: 14, E: 18},
					},
				},
				{Kind: KindText, Text: "Second line.\nWait no."},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cid := m.Chapters[0].ID
	open, err := s.Open(m.ID, cid)
	if err != nil {
		t.Fatal(err)
	}

	// Compute UTF-16 offsets for "teh" and "recieve".
	u16 := utf16.Encode([]rune(rawText))
	findU16 := func(sub string) (int, int) {
		subU16 := utf16.Encode([]rune(sub))
		for i := 0; i <= len(u16)-len(subU16); i++ {
			if slices.Equal(u16[i:i+len(subU16)], subU16) {
				return i, i + len(subU16)
			}
		}
		t.Fatalf("substring %q not found", sub)
		return 0, 0
	}
	s1, e1 := findU16("teh")
	s2, e2 := findU16("recieve")

	// Empty replacement list is a no-op.
	if got, n, err := s.ApplySpellReplacements(m.ID, cid, open.Version, nil); err != nil || n != 0 || got.Version != open.Version {
		t.Fatalf("no-op apply = (n=%d, err=%v)", n, err)
	}

	// Stale base returns ErrConflict with current chapter.
	if cur, _, err := s.ApplySpellReplacements(m.ID, cid, "stale.version", []SpellReplacement{
		{ParagraphIndex: 0, Start: s1, End: e1, Original: "teh", Replacement: "the"},
	}); !errors.Is(err, ErrConflict) || cur.Version != open.Version {
		t.Fatalf("stale base err=%v cur.Version=%q", err, cur.Version)
	}

	// Apply valid replacements (including one where Original != text rejected below first).
	if _, _, err := s.ApplySpellReplacements(m.ID, cid, open.Version, []SpellReplacement{
		{ParagraphIndex: 0, Start: s1, End: e1, Original: "wrong", Replacement: "the"},
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("mismatched Original err = %v, want ErrConflict", err)
	}
	if _, _, err := s.ApplySpellReplacements(m.ID, cid, open.Version, []SpellReplacement{
		{ParagraphIndex: 9, Start: 0, End: 1, Original: "x", Replacement: "y"},
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("out-of-range paragraph err = %v, want ErrInvalid", err)
	}
	if _, _, err := s.ApplySpellReplacements(m.ID, cid, open.Version, []SpellReplacement{
		{ParagraphIndex: 0, Start: s1, End: e1, Original: "teh", Replacement: "the"},
		{ParagraphIndex: 0, Start: s1 + 1, End: e1 + 2, Original: "eh", Replacement: "he"},
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("overlapping replacements err = %v, want ErrInvalid", err)
	}
	if _, _, err := s.ApplySpellReplacements(m.ID, cid, open.Version, []SpellReplacement{
		{ParagraphIndex: 0, Start: 0, End: 999, Original: "x", Replacement: "y"},
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("out-of-range span err = %v, want ErrInvalid", err)
	}

	updated, applied, err := s.ApplySpellReplacements(m.ID, cid, open.Version, []SpellReplacement{
		{ParagraphIndex: 0, Start: s1, End: e1, Original: "teh", Replacement: "the"},
		{ParagraphIndex: 0, Start: s2, End: e2, Original: "recieve", Replacement: "receive"},
	})
	if err != nil {
		t.Fatalf("ApplySpellReplacements: %v", err)
	}
	if applied != 2 {
		t.Fatalf("applied = %d, want 2", applied)
	}
	gotBody, gotMarks := updated.Paragraphs[0].Marked()
	if gotBody != "😀 the receive book" {
		t.Fatalf("updated body = %q, want %q", gotBody, "😀 the receive book")
	}
	if len(gotMarks) != 2 || gotMarks[0] != (Mark{T: text.MarkBold, S: 2, E: 5}) || gotMarks[1] != (Mark{T: text.MarkItalic, S: 14, E: 18}) {
		t.Fatalf("updated marks = %+v", gotMarks)
	}

	// Automatic Keep: true Version snapshot must exist and hold the original text.
	vers, err := s.Versions(m.ID, cid)
	if err != nil || len(vers) != 1 {
		t.Fatalf("Versions = %+v, err=%v (want 1)", vers, err)
	}
	v, err := s.Version(m.ID, cid, vers[0].N)
	if err != nil {
		t.Fatal(err)
	}
	if v.Paragraphs[0].Text() != rawText {
		t.Fatalf("snapshot text = %q, want %q", v.Paragraphs[0].Text(), rawText)
	}
}

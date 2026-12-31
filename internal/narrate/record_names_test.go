package narrate

import (
	"testing"

	"github.com/safari3308/audiobook/internal/book"
)

func TestARecordCannotNameAFileOutsideItsChapter(t *testing.T) {
	store, err := book.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bk, err := store.Create(book.NewBook{
		Title: "T", Language: "en",
		Chapters: []book.NewChapter{{Title: "C1", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Hello."}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cid := bk.Chapters[0].ID
	for name, ok := range map[string]bool{
		cid + "-01.m4a": true, cid + "-100.m4a": true,
		"../../secret": false, cid + "-../x.m4a": false, cid + "-.m4a": false, "ba9876543210-01.m4a": false,
	} {
		data := []byte(`{"parts":[{"file":"` + name + `"}]}`)
		if err := CheckRecord(cid, data); (err == nil) != ok {
			t.Errorf("CheckRecord(%q): %v", name, err)
		}
		_, err := store.DB().Exec(`INSERT OR REPLACE INTO narration_records (book_id, chapter_id, voice, language, speed, text_hash, created_at)
			VALUES (?, ?, 'v', 'en', 1.0, 'h', '2026-01-01T00:00:00Z')`, bk.ID, cid)
		if err != nil {
			t.Fatal(err)
		}
		_, err = store.DB().Exec(`DELETE FROM narration_parts WHERE book_id = ? AND chapter_id = ?`, bk.ID, cid)
		if err != nil {
			t.Fatal(err)
		}
		_, err = store.DB().Exec(`INSERT INTO narration_parts (book_id, chapter_id, part_index, file, duration_seconds, first_sentence, last_sentence, size, timing_json)
			VALUES (?, ?, 1, ?, 1.0, 's0', 's0', 10, '{}')`, bk.ID, cid, name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := LoadRecord(store.DB(), bk.ID, cid); (err == nil) != ok {
			t.Errorf("LoadRecord(%q): %v", name, err)
		}
	}
}

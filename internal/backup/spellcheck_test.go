package backup

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"

	"github.com/safari3308/audiobook/internal/studiodb"
)

func TestSpellcheckDictionaryRoundTripBackupAndRestore(t *testing.T) {
	a, b := newComputer(t), newComputer(t)
	id1 := a.add("VI Book")
	_ = a.add("Other Book")

	s := a.store()
	_, err := s.AddBookDictionaryWord(id1, "Kaelor")
	must(t, err)
	_, err = s.SetAllowEnglish(id1, false)
	must(t, err)
	_, err = s.AddStudioDictionaryWord("GlobalTerm")
	must(t, err)

	d1, err := bookDBDigest(ctx, s.DB(), id1)
	must(t, err)
	_, err = s.AddBookDictionaryWord(id1, "Aethel")
	must(t, err)
	d2, err := bookDBDigest(ctx, s.DB(), id1)
	must(t, err)
	if d1 == d2 {
		t.Fatal("bookDBDigest ignored book_dictionary change")
	}
	must(t, s.Close())

	// Full backup & restore preserves book_dictionary and allow_english.
	fullFile := a.backup()
	b.restore(fullFile, true)

	bs := b.store()
	defer func() { _ = bs.Close() }()
	got, err := bs.BookDictionary(id1)
	must(t, err)
	if got.AllowEnglish {
		t.Fatal("expected AllowEnglish=false after restore")
	}
	if !slices.Equal(got.Words, []string{"aethel", "kaelor"}) {
		t.Fatalf("restored BookDictionary words = %v, want [aethel kaelor]", got.Words)
	}
	// Filtered single-book backup preserves book_dictionary too.
	c := newComputer(t)
	filteredFile := filepath.Join(t.TempDir(), "one.abak")
	res, err := Write(ctx, Options{DataDir: a.data, File: filteredFile, Books: []string{id1}})
	must(t, err)
	if len(res.Titles) != 1 {
		t.Fatalf("filtered backup books = %d, want 1", len(res.Titles))
	}
	c.restore(filteredFile, true)
	cs := c.store()
	defer func() { _ = cs.Close() }()
	gotFiltered, err := cs.BookDictionary(id1)
	must(t, err)
	if gotFiltered.AllowEnglish || !slices.Equal(gotFiltered.Words, []string{"aethel", "kaelor"}) {
		t.Fatalf("filtered restore BookDictionary = %+v", gotFiltered)
	}
}

func TestRestoreV2SchemaWithoutBookDictIntoV3DB(t *testing.T) {
	v2Path := filepath.Join(t.TempDir(), "v2.db")
	v2DB, err := sql.Open("sqlite", "file:"+v2Path)
	must(t, err)
	defer func() { _ = v2DB.Close() }()
	_, err = v2DB.Exec(`
CREATE TABLE books (
    id TEXT PRIMARY KEY, title TEXT NOT NULL, author TEXT NOT NULL, language TEXT NOT NULL,
    source_format TEXT NOT NULL, source_file_name TEXT NOT NULL, cover TEXT NOT NULL,
    contributors_json TEXT NOT NULL, credits TEXT NOT NULL, voice TEXT NOT NULL,
    speed REAL NOT NULL, voice_name TEXT NOT NULL, series TEXT NOT NULL DEFAULT '',
    series_index REAL NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE chapters (
    book_id TEXT NOT NULL, id TEXT NOT NULL, ord INTEGER NOT NULL, title TEXT NOT NULL,
    excluded INTEGER NOT NULL, text_only INTEGER NOT NULL, opening_pages INTEGER NOT NULL,
    kind TEXT NOT NULL, edited INTEGER NOT NULL, paragraph_count INTEGER NOT NULL,
    character_count INTEGER NOT NULL, long_paragraph_count INTEGER NOT NULL, text_hash TEXT NOT NULL,
    PRIMARY KEY (book_id, id)
);
CREATE TABLE chapter_contents (book_id TEXT NOT NULL, chapter_id TEXT NOT NULL, content_json TEXT NOT NULL, PRIMARY KEY (book_id, chapter_id));
CREATE TABLE chapter_history (book_id TEXT NOT NULL, chapter_id TEXT NOT NULL, version_num INTEGER NOT NULL, created_at TEXT NOT NULL, title TEXT NOT NULL, content_json TEXT NOT NULL, PRIMARY KEY (book_id, chapter_id, version_num));
CREATE TABLE chapter_edit_sessions (book_id TEXT NOT NULL, chapter_id TEXT NOT NULL, last_changed_at TEXT NOT NULL, PRIMARY KEY (book_id, chapter_id));
CREATE TABLE undo_snapshots (book_id TEXT NOT NULL, kind TEXT NOT NULL, payload_json TEXT NOT NULL, PRIMARY KEY (book_id, kind));
CREATE TABLE narration_records (book_id TEXT NOT NULL, chapter_id TEXT NOT NULL, voice TEXT NOT NULL, language TEXT NOT NULL, speed REAL NOT NULL, text_hash TEXT NOT NULL, created_at TEXT NOT NULL, PRIMARY KEY (book_id, chapter_id));
CREATE TABLE narration_parts (book_id TEXT NOT NULL, chapter_id TEXT NOT NULL, part_index INTEGER NOT NULL, file TEXT NOT NULL, duration_seconds REAL NOT NULL, first_sentence TEXT NOT NULL, last_sentence TEXT NOT NULL, size INTEGER NOT NULL, timing_json TEXT NOT NULL, PRIMARY KEY (book_id, chapter_id, part_index));

INSERT INTO books VALUES ('cccccccccccc','Legacy V2','Author','vi','txt','legacy.txt','','[]','','',1.0,'','',0,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z');
INSERT INTO chapters VALUES ('cccccccccccc','222222222222',0,'Ch 1',0,0,0,'',0,1,5,0,'hash');
INSERT INTO chapter_contents VALUES ('cccccccccccc','222222222222','{"id":"222222222222","paragraphs":[{"kind":"text","sentences":[{"id":"s1","text":"Xin"}]}]}');
`)
	must(t, err)

	digest, err := bookDBDigest(ctx, v2DB, "cccccccccccc")
	must(t, err)
	if digest == "" {
		t.Fatal("expected non-empty v2 digest")
	}
	expected, err := archiveTargetDigest(ctx, v2DB, "cccccccccccc", digest)
	must(t, err)

	v3Path := filepath.Join(t.TempDir(), "v3.db")
	v3DB, err := studiodb.Open(v3Path)
	must(t, err)
	defer func() { _ = v3DB.Close() }()
	must(t, replaceBooksTx(ctx, v3DB, v2DB, []string{"cccccccccccc"}))

	var allowEnglish int
	must(t, v3DB.QueryRow(`SELECT allow_english FROM books WHERE id = 'cccccccccccc'`).Scan(&allowEnglish))
	if allowEnglish != 1 {
		t.Fatalf("restored v2 allow_english = %d, want 1", allowEnglish)
	}
	gotDigest, err := bookDBDigest(ctx, v3DB, "cccccccccccc")
	must(t, err)
	if gotDigest != expected {
		t.Fatalf("post-restore v3 digest = %q, want archiveTargetDigest %q", gotDigest, expected)
	}
}

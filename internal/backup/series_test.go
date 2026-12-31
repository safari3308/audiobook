package backup

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/studiodb"
)

func TestSeriesRoundTripBackupAndRestore(t *testing.T) {
	a, b := newComputer(t), newComputer(t)
	id1 := a.add("Vol 1")
	_ = a.add("Vol 2")

	s := a.store()
	series := "Chronicles"
	idx := 0.5
	_, err := s.Update(id1, book.MetadataUpdate{Title: "Vol 1", Language: "en", Series: &series, SeriesIndex: &idx})
	must(t, err)
	digestBefore, err := bookDBDigest(ctx, s.DB(), id1)
	must(t, err)

	// Changing series_index must change bookDBDigest.
	idx2 := 1.5
	_, err = s.Update(id1, book.MetadataUpdate{Title: "Vol 1", Language: "en", Series: &series, SeriesIndex: &idx2})
	must(t, err)
	digestAfter, err := bookDBDigest(ctx, s.DB(), id1)
	must(t, err)
	if digestBefore == digestAfter {
		t.Fatal("bookDBDigest ignored series_index change")
	}
	must(t, s.Close())

	// Full backup & restore preserves series metadata.
	fullFile := a.backup()
	b.restore(fullFile, true)
	got := b.readManifest(id1)
	if got.Series != "Chronicles" || got.SeriesIndex != 1.5 {
		t.Fatalf("full restore series = (%q, %v), want (Chronicles, 1.5)", got.Series, got.SeriesIndex)
	}

	// Single-book filtered backup (copyFilteredDB) & restore preserves series metadata.
	c := newComputer(t)
	filteredFile := filepath.Join(t.TempDir(), "one.abak")
	res, err := Write(ctx, Options{DataDir: a.data, File: filteredFile, Books: []string{id1}})
	must(t, err)
	if len(res.Titles) != 1 {
		t.Fatalf("filtered backup books = %d, want 1", len(res.Titles))
	}
	c.restore(filteredFile, true)
	gotFiltered := c.readManifest(id1)
	if gotFiltered.Series != "Chronicles" || gotFiltered.SeriesIndex != 1.5 {
		t.Fatalf("filtered restore series = (%q, %v), want (Chronicles, 1.5)", gotFiltered.Series, gotFiltered.SeriesIndex)
	}
}

func TestRestoreV1SchemaIntoV2DB(t *testing.T) {
	// Build a minimal schema-v1 SQLite database without series or series_index columns.
	v1Path := filepath.Join(t.TempDir(), "v1.db")
	v1DB, err := sql.Open("sqlite", "file:"+v1Path)
	must(t, err)
	defer func() { _ = v1DB.Close() }()
	_, err = v1DB.Exec(`
CREATE TABLE books (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    author TEXT NOT NULL,
    language TEXT NOT NULL,
    source_format TEXT NOT NULL,
    source_file_name TEXT NOT NULL,
    cover TEXT NOT NULL,
    contributors_json TEXT NOT NULL,
    credits TEXT NOT NULL,
    voice TEXT NOT NULL,
    speed REAL NOT NULL,
    voice_name TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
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

INSERT INTO books VALUES ('aaaaaaaaaaaa','Legacy Book','Author','en','txt','legacy.txt','','[]','','',1.0,'','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z');
INSERT INTO chapters VALUES ('aaaaaaaaaaaa','111111111111',0,'Ch 1',0,0,0,'',0,1,5,0,'hash');
INSERT INTO chapter_contents VALUES ('aaaaaaaaaaaa','111111111111','{"id":"111111111111","paragraphs":[{"kind":"text","sentences":[{"id":"s1","text":"Hello"}]}]}');
`)
	must(t, err)

	// Hashing a v1 DB succeeds using only v1 columns.
	digest, err := bookDBDigest(ctx, v1DB, "aaaaaaaaaaaa")
	must(t, err)
	if digest == "" {
		t.Fatal("expected non-empty v1 digest")
	}

	// Restoring a v1 DB book into a v2 DB succeeds and defaults series/series_index.
	v2Path := filepath.Join(t.TempDir(), "v2.db")
	v2DB, err := studiodb.Open(v2Path)
	must(t, err)
	defer func() { _ = v2DB.Close() }()
	must(t, replaceBooksTx(ctx, v2DB, v1DB, []string{"aaaaaaaaaaaa"}))

	var title, series string
	var seriesIndex float64
	must(t, v2DB.QueryRow(`SELECT title, series, series_index FROM books WHERE id = 'aaaaaaaaaaaa'`).Scan(&title, &series, &seriesIndex))
	if title != "Legacy Book" || series != "" || seriesIndex != 0 {
		t.Fatalf("restored v1 book = (%q, %q, %v), want (Legacy Book, '', 0)", title, series, seriesIndex)
	}
}

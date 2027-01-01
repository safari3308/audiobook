package studiodb

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenPragmasAndSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "studio.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = db.Close() }()

	if got := db.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("MaxOpenConnections = %d, want 1", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat db: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("db perm = %o, want 0600", perm)
	}

	var journalMode string
	if err := db.QueryRow(`PRAGMA journal_mode`).Scan(&journalMode); err != nil || strings.ToLower(journalMode) != "wal" {
		t.Fatalf("journal_mode = %q, err = %v", journalMode, err)
	}
	var fk int
	if err := db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys = %d, err = %v", fk, err)
	}
	var busy int
	if err := db.QueryRow(`PRAGMA busy_timeout`).Scan(&busy); err != nil || busy != 5000 {
		t.Fatalf("busy_timeout = %d, err = %v", busy, err)
	}
	var syncMode int
	if err := db.QueryRow(`PRAGMA synchronous`).Scan(&syncMode); err != nil || syncMode != 1 {
		t.Fatalf("synchronous = %d, err = %v (want 1=NORMAL)", syncMode, err)
	}
	var autoVacuum int
	if err := db.QueryRow(`PRAGMA auto_vacuum`).Scan(&autoVacuum); err != nil || autoVacuum != 2 {
		t.Fatalf("auto_vacuum = %d, err = %v (want 2=INCREMENTAL)", autoVacuum, err)
	}

	wantTables := []string{
		"schema_migrations",
		"books",
		"chapters",
		"chapter_contents",
		"chapter_history",
		"chapter_edit_sessions",
		"undo_snapshots",
		"narration_records",
		"narration_parts",
		"book_dictionary",
		"studio_dictionary",
		"proofread_cache",
	}
	for _, tbl := range wantTables {
		var name string
		err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&name)
		if err != nil || name != tbl {
			t.Fatalf("table %s missing: err=%v", tbl, err)
		}
	}

	var idx string
	if err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type='index' AND name='idx_chapters_book_ord'`).Scan(&idx); err != nil {
		t.Fatalf("index idx_chapters_book_ord missing: %v", err)
	}

	var ver int
	if err := db.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&ver); err != nil || ver != len(migrations) {
		t.Fatalf("schema version = %d, want %d (err=%v)", ver, len(migrations), err)
	}

	// Reopening is idempotent.
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	ro, err := OpenReadOnly(path)
	if err != nil {
		t.Fatalf("OpenReadOnly: %v", err)
	}
	var roCount int
	if err := ro.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&roCount); err != nil || roCount != len(migrations) {
		t.Fatalf("read-only query = (%d, %v), want (%d, nil)", roCount, err, len(migrations))
	}
	if _, err := ro.Exec(`DELETE FROM schema_migrations`); err == nil {
		t.Fatal("OpenReadOnly must reject writes")
	}
	_ = ro.Close()
	if got := buildReadOnlyDSN("file:foo.db?cache=shared"); !strings.Contains(got, "mode=ro") || !strings.Contains(got, "cache=shared") {
		t.Fatalf("buildReadOnlyDSN with query = %q", got)
	}
	if got := buildReadOnlyDSN("file:foo.db"); !strings.Contains(got, "mode=ro") {
		t.Fatalf("buildReadOnlyDSN without query = %q", got)
	}
	db2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = db2.Close() }()
	var count int
	if err := db2.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil || count != len(migrations) {
		t.Fatalf("migration count after reopen = %d, want %d (err=%v)", count, len(migrations), err)
	}
}

func TestForeignKeyCascadeAndIncrementalVacuum(t *testing.T) {
	path := filepath.Join(t.TempDir(), "studio.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = db.Close() }()

	stmts := []string{
		`INSERT INTO books (id, title, author, language, source_format, source_file_name, cover, contributors_json, credits, voice, speed, voice_name, created_at, updated_at)
		 VALUES ('b1', 'Title', 'Author', 'en', 'epub', 'book.epub', '', '[]', '', '', 1.0, '', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		`INSERT INTO chapters (book_id, id, ord, title, excluded, text_only, opening_pages, kind, edited, paragraph_count, character_count, long_paragraph_count, text_hash)
		 VALUES ('b1', 'c1', 0, 'Ch 1', 0, 0, 0, '', 0, 1, 5, 0, 'hash')`,
		`INSERT INTO chapter_contents (book_id, chapter_id, content_json) VALUES ('b1', 'c1', '` + strings.Repeat("x", 16384) + `')`,
		`INSERT INTO chapter_history (book_id, chapter_id, version_num, created_at, title, content_json) VALUES ('b1', 'c1', 1, '2026-01-01T00:00:00Z', 'Ch 1', '{}')`,
		`INSERT INTO chapter_edit_sessions (book_id, chapter_id, last_changed_at) VALUES ('b1', 'c1', '2026-01-01T00:00:00Z')`,
		`INSERT INTO undo_snapshots (book_id, kind, payload_json) VALUES ('b1', 'reflow', '{}')`,
		`INSERT INTO narration_records (book_id, chapter_id, voice, language, speed, text_hash, created_at) VALUES ('b1', 'c1', 'v', 'en', 1.0, 'hash', '2026-01-01T00:00:00Z')`,
		`INSERT INTO narration_parts (book_id, chapter_id, part_index, file, duration_seconds, first_sentence, last_sentence, size, timing_json) VALUES ('b1', 'c1', 1, 'c1-01.m4a', 1.0, 's1', 's1', 100, '{}')`,
		`INSERT INTO book_dictionary (book_id, word, created_at) VALUES ('b1', 'kaelor', '2026-01-01T00:00:00Z')`,
		`INSERT INTO proofread_cache (book_id, chapter_id, paragraph_hash, llm_model, issues_json, created_at) VALUES ('b1', 'c1', 'phash1', 'qwen2.5:7b', '[]', '2026-01-01T00:00:00Z')`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("exec failed: %v", err)
		}
	}

	if _, err := db.Exec(`DELETE FROM books WHERE id='b1'`); err != nil {
		t.Fatalf("delete book: %v", err)
	}

	for _, tbl := range []string{"chapters", "chapter_contents", "chapter_history", "chapter_edit_sessions", "undo_snapshots", "narration_records", "narration_parts", "book_dictionary", "proofread_cache"} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tbl).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", tbl, err)
		}
		if n != 0 {
			t.Fatalf("%s has %d leftover rows after cascade delete", tbl, n)
		}
	}

	if err := IncrementalVacuum(context.Background(), db); err != nil {
		t.Fatalf("IncrementalVacuum: %v", err)
	}
}

func TestOpenSpecialPathsAndMemory(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open memory: %v", err)
	}
	_ = db.Close()

	special := filepath.Join(t.TempDir(), "a?b#c%d.db")
	db2, err := Open(special)
	if err != nil {
		t.Fatalf("Open special path: %v", err)
	}
	_ = db2.Close()

	fileURI := "file:" + filepath.Join(t.TempDir(), "uri.db") + "?cache=shared"
	db3, err := Open(fileURI)
	if err != nil {
		t.Fatalf("Open file URI: %v", err)
	}
	_ = db3.Close()

	fileURIPlain := "file:" + filepath.Join(t.TempDir(), "plain.db")
	db4, err := Open(fileURIPlain)
	if err != nil {
		t.Fatalf("Open plain file URI: %v", err)
	}
	_ = db4.Close()
}

func TestOpenAndVacuumErrors(t *testing.T) {
	// Parent path is a regular file, so MkdirAll fails.
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(filepath.Join(blocker, "studio.db")); err == nil {
		t.Fatal("expected Open error when parent is a file")
	}

	// Corrupt file causes migrate to fail cleanly and close the handle.
	corrupt := filepath.Join(t.TempDir(), "corrupt.db")
	if err := os.WriteFile(corrupt, []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(corrupt); err == nil {
		t.Fatal("expected Open error for corrupt database")
	}

	// IncrementalVacuum on a closed DB returns an error.
	db, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open memory: %v", err)
	}
	_ = db.Close()
	if err := IncrementalVacuum(context.Background(), db); err == nil {
		t.Fatal("expected IncrementalVacuum error on closed DB")
	}

	// migrate on a closed DB returns an error.
	if err := migrate(db); err == nil {
		t.Fatal("expected migrate error on closed DB")
	}

	// Bad SQL in a migration rolls back cleanly.
	db2, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open memory: %v", err)
	}
	defer func() { _ = db2.Close() }()
	orig := migrations
	defer func() { migrations = orig }()
	wantVer := len(migrations)
	migrations = append(migrations, migration{version: wantVer + 1, sql: "INVALID SQL;"})
	err = migrate(db2)
	if err == nil {
		t.Fatal("expected migrate error for invalid SQL")
	}
	var ver int
	if err := db2.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&ver); err != nil || ver != wantVer {
		t.Fatalf("version after failed migration = %d (err=%v), want %d", ver, err, wantVer)
	}
}

func TestMigrationV2FromV1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "studio.db")
	orig := migrations
	migrations = orig[:1]
	db1, err := Open(path)
	migrations = orig
	if err != nil {
		t.Fatalf("Open v1: %v", err)
	}
	if _, err := db1.Exec(`INSERT INTO books (id, title, author, language, source_format, source_file_name, cover, contributors_json, credits, voice, speed, voice_name, created_at, updated_at)
		VALUES ('aaaaaaaaaaaa', 'Old Book', 'Author', 'en', 'epub', 'old.epub', '', '[]', '', '', 1.0, '', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert v1 book: %v", err)
	}
	if _, err := db1.Exec(`INSERT INTO chapters (book_id, id, ord, title, excluded, text_only, opening_pages, kind, edited, paragraph_count, character_count, long_paragraph_count, text_hash)
		VALUES ('aaaaaaaaaaaa', '111111111111', 0, 'Ch 1', 0, 0, 0, '', 0, 1, 5, 0, 'hash')`); err != nil {
		t.Fatalf("insert v1 chapter: %v", err)
	}
	if err := db1.Close(); err != nil {
		t.Fatalf("close v1: %v", err)
	}

	db2, err := Open(path)
	if err != nil {
		t.Fatalf("upgrade to v2: %v", err)
	}
	defer func() { _ = db2.Close() }()

	var ver int
	if err := db2.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&ver); err != nil || ver != len(migrations) {
		t.Fatalf("schema version = %d (err=%v), want %d", ver, err, len(migrations))
	}
	var title, series string
	var seriesIndex float64
	var allowEnglish int
	if err := db2.QueryRow(`SELECT title, series, series_index, allow_english FROM books WHERE id = 'aaaaaaaaaaaa'`).Scan(&title, &series, &seriesIndex, &allowEnglish); err != nil {
		t.Fatalf("read upgraded book: %v", err)
	}
	if title != "Old Book" || series != "" || seriesIndex != 0 || allowEnglish != 1 {
		t.Fatalf("upgraded book = (%q, %q, %v, %d)", title, series, seriesIndex, allowEnglish)
	}
	var chCount int
	if err := db2.QueryRow(`SELECT COUNT(*) FROM chapters WHERE book_id = 'aaaaaaaaaaaa'`).Scan(&chCount); err != nil || chCount != 1 {
		t.Fatalf("chapter count = %d (err=%v), want 1", chCount, err)
	}
}

func TestMigrationV3FromV2(t *testing.T) {
	path := filepath.Join(t.TempDir(), "studio.db")
	orig := migrations
	migrations = orig[:2]
	db2, err := Open(path)
	migrations = orig
	if err != nil {
		t.Fatalf("Open v2: %v", err)
	}
	if _, err := db2.Exec(`INSERT INTO books (id, title, author, language, source_format, source_file_name, cover, contributors_json, credits, voice, speed, voice_name, series, series_index, created_at, updated_at)
		VALUES ('bbbbbbbbbbbb', 'V2 Book', 'Author', 'vi', 'epub', 'v2.epub', '', '[]', '', '', 1.0, '', 'Saga', 2.0, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert v2 book: %v", err)
	}
	if err := db2.Close(); err != nil {
		t.Fatalf("close v2: %v", err)
	}

	db3, err := Open(path)
	if err != nil {
		t.Fatalf("upgrade to v3: %v", err)
	}
	defer func() { _ = db3.Close() }()

	var ver int
	if err := db3.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&ver); err != nil || ver != len(migrations) {
		t.Fatalf("schema version = %d (err=%v), want %d", ver, err, len(migrations))
	}
	var allowEnglish int
	var series string
	if err := db3.QueryRow(`SELECT series, allow_english FROM books WHERE id = 'bbbbbbbbbbbb'`).Scan(&series, &allowEnglish); err != nil {
		t.Fatalf("read upgraded book: %v", err)
	}
	if series != "Saga" || allowEnglish != 1 {
		t.Fatalf("upgraded v2 book = (%q, %d), want (Saga, 1)", series, allowEnglish)
	}
	if _, err := db3.Exec(`INSERT INTO book_dictionary (book_id, word, created_at) VALUES ('bbbbbbbbbbbb', 'name', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert book_dictionary: %v", err)
	}
	if _, err := db3.Exec(`INSERT INTO studio_dictionary (word, created_at) VALUES ('global', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert studio_dictionary: %v", err)
	}
}

func TestMigrationV4FromV3(t *testing.T) {
	path := filepath.Join(t.TempDir(), "studio.db")
	orig := migrations
	migrations = orig[:3]
	db3, err := Open(path)
	migrations = orig
	if err != nil {
		t.Fatalf("Open v3: %v", err)
	}
	if _, err := db3.Exec(`INSERT INTO books (id, title, author, language, source_format, source_file_name, cover, contributors_json, credits, voice, speed, voice_name, series, series_index, allow_english, created_at, updated_at)
		VALUES ('cccccccccccc', 'V3 Book', 'Author', 'vi', 'epub', 'v3.epub', '', '[]', '', '', 1.0, '', '', 0, 1, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert v3 book: %v", err)
	}
	if _, err := db3.Exec(`INSERT INTO chapters (book_id, id, ord, title, excluded, text_only, opening_pages, kind, edited, paragraph_count, character_count, long_paragraph_count, text_hash)
		VALUES ('cccccccccccc', 'ch1', 0, 'Ch 1', 0, 0, 0, '', 0, 1, 5, 0, 'hash')`); err != nil {
		t.Fatalf("insert v3 chapter: %v", err)
	}
	if err := db3.Close(); err != nil {
		t.Fatalf("close v3: %v", err)
	}

	db4, err := Open(path)
	if err != nil {
		t.Fatalf("upgrade to v4: %v", err)
	}
	defer func() { _ = db4.Close() }()

	var ver int
	if err := db4.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&ver); err != nil || ver != 4 {
		t.Fatalf("schema version = %d (err=%v), want 4", ver, err)
	}
	if _, err := db4.Exec(`INSERT INTO proofread_cache (book_id, chapter_id, paragraph_hash, llm_model, issues_json, created_at)
		VALUES ('cccccccccccc', 'ch1', 'abc123', 'model-a', '[]', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert proofread_cache: %v", err)
	}
	// Deleting the chapter cascades to proofread_cache.
	if _, err := db4.Exec(`DELETE FROM chapters WHERE book_id = 'cccccccccccc' AND id = 'ch1'`); err != nil {
		t.Fatalf("delete chapter: %v", err)
	}
	var count int
	if err := db4.QueryRow(`SELECT COUNT(*) FROM proofread_cache`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("proofread_cache count after chapter delete = %d (err=%v), want 0", count, err)
	}
}

// Package studiodb opens and migrates Studio's SQLite database (ADR-0018).
package studiodb

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure Go driver
)

const timeLayout = "2006-01-02T15:04:05.000000000Z"

var dsnPathEscaper = strings.NewReplacer("?", "%3f", "#", "%23", "%", "%25")

type migration struct {
	version int
	sql     string
}

var migrations = []migration{
	{
		version: 1,
		sql: `
CREATE TABLE IF NOT EXISTS books (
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

CREATE TABLE IF NOT EXISTS chapters (
    book_id TEXT NOT NULL,
    id TEXT NOT NULL,
    ord INTEGER NOT NULL,
    title TEXT NOT NULL,
    excluded INTEGER NOT NULL,
    text_only INTEGER NOT NULL,
    opening_pages INTEGER NOT NULL,
    kind TEXT NOT NULL,
    edited INTEGER NOT NULL,
    paragraph_count INTEGER NOT NULL,
    character_count INTEGER NOT NULL,
    long_paragraph_count INTEGER NOT NULL,
    text_hash TEXT NOT NULL,
    PRIMARY KEY (book_id, id),
    FOREIGN KEY (book_id) REFERENCES books(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_chapters_book_ord ON chapters(book_id, ord);

CREATE TABLE IF NOT EXISTS chapter_contents (
    book_id TEXT NOT NULL,
    chapter_id TEXT NOT NULL,
    content_json TEXT NOT NULL,
    PRIMARY KEY (book_id, chapter_id),
    FOREIGN KEY (book_id, chapter_id) REFERENCES chapters(book_id, id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS chapter_history (
    book_id TEXT NOT NULL,
    chapter_id TEXT NOT NULL,
    version_num INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    title TEXT NOT NULL,
    content_json TEXT NOT NULL,
    PRIMARY KEY (book_id, chapter_id, version_num),
    FOREIGN KEY (book_id, chapter_id) REFERENCES chapters(book_id, id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS chapter_edit_sessions (
    book_id TEXT NOT NULL,
    chapter_id TEXT NOT NULL,
    last_changed_at TEXT NOT NULL,
    PRIMARY KEY (book_id, chapter_id),
    FOREIGN KEY (book_id, chapter_id) REFERENCES chapters(book_id, id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS undo_snapshots (
    book_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    payload_json TEXT NOT NULL,
    PRIMARY KEY (book_id, kind),
    FOREIGN KEY (book_id) REFERENCES books(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS narration_records (
    book_id TEXT NOT NULL,
    chapter_id TEXT NOT NULL,
    voice TEXT NOT NULL,
    language TEXT NOT NULL,
    speed REAL NOT NULL,
    text_hash TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (book_id, chapter_id),
    FOREIGN KEY (book_id, chapter_id) REFERENCES chapters(book_id, id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS narration_parts (
    book_id TEXT NOT NULL,
    chapter_id TEXT NOT NULL,
    part_index INTEGER NOT NULL,
    file TEXT NOT NULL,
    duration_seconds REAL NOT NULL,
    first_sentence TEXT NOT NULL,
    last_sentence TEXT NOT NULL,
    size INTEGER NOT NULL,
    timing_json TEXT NOT NULL,
    PRIMARY KEY (book_id, chapter_id, part_index),
    FOREIGN KEY (book_id, chapter_id) REFERENCES narration_records(book_id, chapter_id) ON DELETE CASCADE
);
`,
	},
	{
		version: 2,
		sql: `
ALTER TABLE books ADD COLUMN series TEXT NOT NULL DEFAULT '';
ALTER TABLE books ADD COLUMN series_index REAL NOT NULL DEFAULT 0;
`,
	},
	{
		version: 3,
		sql: `
CREATE TABLE IF NOT EXISTS book_dictionary (
    book_id TEXT NOT NULL,
    word TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (book_id, word),
    FOREIGN KEY (book_id) REFERENCES books(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS studio_dictionary (
    word TEXT PRIMARY KEY,
    created_at TEXT NOT NULL
);

ALTER TABLE books ADD COLUMN allow_english INTEGER NOT NULL DEFAULT 1;
`,
	},
	{
		version: 4,
		sql: `
CREATE TABLE IF NOT EXISTS proofread_cache (
    book_id TEXT NOT NULL,
    chapter_id TEXT NOT NULL,
    paragraph_hash TEXT NOT NULL,
    llm_model TEXT NOT NULL,
    issues_json TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (book_id, chapter_id, paragraph_hash, llm_model),
    FOREIGN KEY (book_id, chapter_id) REFERENCES chapters(book_id, id) ON DELETE CASCADE
);
`,
	},
}

// Open opens (creating if needed) Studio's SQLite database at path, configures pragmas,
// limits the pool to a single connection for writer safety, and runs pending schema migrations.
func Open(path string) (*sql.DB, error) {
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("create studio db dir: %w", err)
		}
	}
	dsn := buildDSN(path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open studio db: %w", err)
	}
	// Single connection ensures PRAGMAs (notably foreign_keys) apply consistently and avoids SQLITE_BUSY.
	db.SetMaxOpenConns(1)
	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		_ = os.Chmod(path, 0o600)
	}
	return db, nil
}

// OpenReadOnly opens an existing SQLite database strictly read-only without running migrations,
// changing journal mode, creating sidecar files, or altering permissions.
func OpenReadOnly(path string) (*sql.DB, error) {
	dsn := buildReadOnlyDSN(path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open studio db read-only: %w", err)
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func buildReadOnlyDSN(path string) string {
	const pragmas = "mode=ro&_pragma=busy_timeout(5000)"
	if strings.HasPrefix(path, "file:") {
		if strings.Contains(path, "?") {
			return path + "&" + pragmas
		}
		return path + "?" + pragmas
	}
	return "file:" + dsnPathEscaper.Replace(path) + "?" + pragmas
}

func buildDSN(path string) string {
	const pragmas = "_pragma=journal_mode(WAL)" +
		"&_pragma=foreign_keys(ON)" +
		"&_pragma=busy_timeout(5000)" +
		"&_pragma=synchronous(NORMAL)" +
		"&_pragma=auto_vacuum(INCREMENTAL)"
	if path == ":memory:" {
		return "file::memory:?" + pragmas
	}
	if strings.HasPrefix(path, "file:") {
		if strings.Contains(path, "?") {
			return path + "&" + pragmas
		}
		return path + "?" + pragmas
	}
	return "file:" + dsnPathEscaper.Replace(path) + "?" + pragmas
}

func migrate(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	var current int
	if err := db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}

	for _, m := range migrations {
		if m.version <= current {
			continue
		}
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", m.version, err)
		}
		if _, err := tx.Exec(m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply migration %d: %w", m.version, err)
		}
		if _, err := tx.Exec(
			`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`,
			m.version, time.Now().UTC().Format(timeLayout),
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %d: %w", m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", m.version, err)
		}
	}
	return nil
}

// IncrementalVacuum reclaims free database pages after deleting a Book or clearing audio.
func IncrementalVacuum(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `PRAGMA incremental_vacuum`); err != nil {
		return fmt.Errorf("incremental vacuum: %w", err)
	}
	return nil
}

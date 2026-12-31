# Plan 043 — Studio SQLite Book Storage

## SQLite Schema (`studio.db`)

```sql
CREATE TABLE IF NOT EXISTS schema_migrations (
    version INTEGER PRIMARY KEY,
    applied_at TEXT NOT NULL
);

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
    kind TEXT NOT NULL, -- 'bulk_split' | 'reflow' | 'cursor_split'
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
```

## Package Breakdown & Phasing

- **`internal/studiodb`:** Opens and migrates `studio.db` (`modernc.org/sqlite`), configures pragmas (`WAL`, `foreign_keys=ON`, `busy_timeout=5000`, `synchronous=NORMAL`, `auto_vacuum=INCREMENTAL`), sets `db.SetMaxOpenConns(1)` for writer safety, and provides `IncrementalVacuum`.
- **`internal/book`:** `Store` backed by `*sql.DB` plus media `dir`. Move `TextHash(paragraphs)` into `internal/book` (re-export/call from `internal/narrate`) so `chapters.text_hash` is computed on every write and matches `narrate.TextHash` byte-for-byte. `chapterStats` computes `paragraph_count`, `character_count`, `long_paragraph_count`, and `text_hash`.
- **`internal/narrate`:** SQLite-backed `LoadRecord`, `SaveRecord` (including timings), `LoadTiming`, and `DeleteRecord`. `Manager.Chapters(bookID)` queries `chapters` LEFT JOIN `narration_records` + `narration_parts` without loading `chapter_contents`. Clear audio removes `.m4a` files and triggers `IncrementalVacuum`.
- **`internal/publish`:** `package.go`, `readiness.go`, and verification read manifest, chapter JSON, and timing JSON from `book.Store` / `narrate` (in-memory bytes + SHA-256) while still streaming `audio/*.m4a` and `cover.*` from disk.
- **`internal/studiodb` / `internal/book` migration:** Idempotent startup auto-migration for legacy FS **Book** folders (`book.json`, `chapters/`, `history/`, `undo-*`, `audio/*.json`, `timing/`). Legacy JSON files are deleted only after DB commit and count/integrity checks pass.
- **`internal/backup`:** Format v2 writer (`VACUUM INTO` for full backup; filtered SQLite copy for `--book ID` + media zip entries) and transactional v2 + legacy v1 restorer.
- **`cmd/audiobook`:** Open `studio.db`, run auto-migration, wire into `book.Store`, `narrate.Manager`, `publish.Manager`, and `backup`.

## Key Pitfalls

- **`TextHash` consistency:** `chapters.text_hash` computed by `internal/book` must match `narrate.TextHash` byte-for-byte (single shared helper in `internal/book`).
- **Foreign key enforcement:** `ON DELETE CASCADE` requires `PRAGMA foreign_keys=ON` on every connection (set via DSN pragma and `db.SetMaxOpenConns(1)` to avoid `SQLITE_BUSY` with `modernc.org/sqlite`).
- **Backup/restore recovery:** `backup.Recover` must safely handle interrupted `studio.db` + media swaps without losing existing **Books**.
- **Binary boundary:** `TestCommandDependenciesStaySeparated` must stay green (**Hosting** must never import `studiodb` or `book`).

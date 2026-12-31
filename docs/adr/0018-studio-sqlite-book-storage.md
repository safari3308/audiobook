# ADR-0018: Studio Stores Working Books in SQLite; Binary Media Stays on Disk

- **Status:** Accepted
- **Date:** 2026-12-31

## Context

Studio previously stored every **Book** on the filesystem as `book.json`, `chapters/<chapter-id>.json`, `history/`, `undo-*`, `audio/<chapter-id>.json`, and `timing/<chapter-id>-PP.json`.

- Opening a 1,500-chapter **Book** read and parsed every chapter JSON file twice (`book.Store.Stats` and `narrate.Manager.Chapters` — ~3,000+ file opens and JSON parses), and listing **Books** parsed every full `book.json`.
- Managing hundreds of long **Books** produced hundreds of thousands of tiny JSON files, making OS-level backups and copies slow.
- Authors already have **Export** (EPUB) as a single-file portable text archive, and audio is reproducible via the **TTS Service**.
- SQLite (`modernc.org/sqlite`, already permitted by Constitution III) comfortably handles hundreds of **Books** (~1–3 GB for 500 large Books) without introducing an external database server like PostgreSQL.

## Decision

- Studio uses a single SQLite database (`<data-dir>/studio.db`) as the Source of Truth for **Book** metadata, **Chapter** text, precomputed **Chapter** stats (`paragraph_count`, `character_count`, `long_paragraph_count`) and `text_hash`, **Chapter** **Versions** (history), undo snapshots (bulk split, reflow, cursor split), narration records, and **Part** timings.
- **Chapter** metadata (`chapters`) and **Chapter** text (`chapter_contents`) are split into separate tables so listing **Books**, computing stats, and checking narration status never read large text pages. `content_json` is stored as plain JSON text.
- The filesystem under `<data-dir>/books/<book-id>/` holds binary media only: `cover.*`, `audio/<chapter-id>-PP.m4a`, and `cache/tts/`.
- `studio.db` opens with `PRAGMA journal_mode=WAL`, `PRAGMA foreign_keys=ON`, `PRAGMA busy_timeout=5000`, `PRAGMA synchronous=NORMAL`, and `PRAGMA auto_vacuum=INCREMENTAL` (running `PRAGMA incremental_vacuum` after deleting a **Book** or clearing audio).
- Existing filesystem **Books** auto-migrate once at Studio startup inside a transaction; legacy JSON files (`book.json`, `chapters/`, `history/`, `undo-*`, `audio/*.json`, `timing/`) are removed only after commit and integrity verification.
- **Publish** builds `book.json`, `chapters/<chapter-id>.json`, and `timing/<chapter-id>-PP.json` from `studio.db` and streams binary media from disk; **Hosting** is completely unchanged.
- **Backup** bumps to format version 2: `backup.json` (`version: 2`), a self-contained `studio.db` (via `VACUUM INTO` for full backup, or selected **Book** rows copied into a fresh SQLite file for `--book ID`), and media folders. **Restore** replaces whole **Books** transactionally in the target `studio.db` without touching other **Books**, and continues to accept format version 1 archives.

## Consequences

- Listing **Books** and opening a **Book** (including narration status) drop from thousands of file reads to indexed SQLite queries (<5 ms).
- Hundreds of thousands of small JSON files are eliminated, speeding up backups and OS operations.
- Multi-chapter mutations (**Bulk Split**, **Reflow**, merge, undo) become ACID transactions.
- Requires amending Constitution IV and ADR-0002 (Studio scope only) and a one-time startup migration.

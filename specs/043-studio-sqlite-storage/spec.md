# Spec 043 — Studio SQLite Book Storage

## Problem

Studio stores every **Book** as `book.json`, `chapters/<cid>.json`, `history/`, `undo-*`, `audio/<cid>.json`, and `timing/<cid>-PP.json`. Listing **Books** parses every full `book.json`, and opening a 1,500-chapter **Book** reads and parses all chapter JSON files twice (`book.Store.Stats` and `narrate.Manager.Chapters` — ~3,000+ file opens/parses). Managing hundreds of long **Books** creates hundreds of thousands of small JSON files, causing visible UI delays and slow OS-level backups.

## Goals

- Move Studio's working copy of **Book** metadata, **Chapter** text, precomputed stats, `text_hash`, **Versions**, undo snapshots, narration records, and **Part** timings into a single SQLite database (`studio.db`).
- Keep only binary media (`cover.*`, `audio/<cid>-PP.m4a`, `cache/tts/`) on the filesystem under `books/<book-id>/`.
- Eliminate thousands of JSON reads when listing **Books**, loading **Book** details, and checking narration status.
- Auto-migrate existing legacy filesystem **Books** safely at startup and bump **Backup** to format v2 while preserving v1 restore compatibility.

## Non-Goals

- Changing **Hosting** storage, APIs, or the published **Book** package contract (ADR-0002 remains unchanged for **Hosting**).
- Introducing an external database server (e.g., PostgreSQL).
- Breaking Studio HTTP API contracts or changing the React UI.

## Functional Requirements

- **FR-1 (Studio SQLite Database):** Open a single `<data-dir>/studio.db` using `modernc.org/sqlite` (`CGO_ENABLED=0`) with `PRAGMA journal_mode=WAL`, `PRAGMA foreign_keys=ON`, `PRAGMA busy_timeout=5000`, `PRAGMA synchronous=NORMAL`, and `PRAGMA auto_vacuum=INCREMENTAL`.
- **FR-2 (Book & Chapter Storage):** Store `books`, `chapters` (with precomputed `paragraph_count`, `character_count`, `long_paragraph_count`, and `text_hash`), and separate `chapter_contents` (`content_json` as plain JSON text). `Store.List`, `Store.Stats`, and `narrate.Manager.Chapters` must read only metadata/index tables and never load `chapter_contents`.
- **FR-3 (Versions & Undo in SQLite):** Store **Chapter** **Versions** (up to 10 newest per **Chapter** plus edit session timestamp) and undo snapshots (**Bulk Split**, **Reflow**, cursor **Split**) in `studio.db` so they participate in ACID transactions with **Chapter** edits.
- **FR-4 (Narration Records & Timings in SQLite):** Store `narration_records` and `narration_parts` (including `timing_json`) in `studio.db`. Keep binary `audio/<cid>-PP.m4a`, `cover.*`, and `cache/tts/` on disk under `books/<book-id>/`. Deleting a **Book** or clearing audio removes media files and runs `PRAGMA incremental_vacuum`.
- **FR-5 (Publish & Export Compatibility):** **Publish** serializes `book.json`, `chapters/<cid>.json`, and `timing/<cid>-PP.json` from `studio.db` and streams binary media from disk; **Hosting** receives the exact same **Book** package contract. **Export** (EPUB) and **Preview** work identically.
- **FR-6 (Automatic Startup Migration):** On startup, if legacy **Book** folders (`books/<id>/book.json`) exist, migrate each **Book** (metadata, chapters, history, undo snapshots, narration records, timings) into `studio.db` inside a transaction, verify counts/integrity, and only then remove legacy JSON files while preserving `cover.*`, `audio/*.m4a`, and `cache/tts/`. Must be idempotent on restart if interrupted.
- **FR-7 (Backup v2 & Legacy v1 Restore):** `audiobook backup` writes a format `version: 2` zip containing `backup.json`, `studio.db` (`VACUUM INTO` for full backup; filtered SQLite copy for `--book ID`), and media files (`cover.*`, `audio/*.m4a`, optional `cache/`). `audiobook restore` replaces whole **Books** transactionally in the target `studio.db` and swaps media folders without touching other **Books**, and still restores legacy `version: 1` backups into `studio.db`.
- **FR-8 (Quality & Boundary Gates):** `TestCommandDependenciesStaySeparated` stays green (**Hosting** never imports Studio DB packages); `>= 80%` coverage on new/modified code; `gofmt -l .`, `go vet ./...`, `go test -race ./...`, and `CGO_ENABLED=0 go build ./...` green.

## Author Acceptance Checklist (T11)

1. Startup auto-migrates existing legacy **Books** into `studio.db` without losing text, audio, covers, or narration state; legacy JSON files are cleaned up.
2. Loading Studio **Book** list and opening a 1,000+ chapter **Book** (details + narration tab) completes near-instantly with no chapter JSON reads.
3. Editing, **Bulk Split** + Undo, **Reflow** + Undo, **Versions**, **Clear Audio**, **Export** EPUB, and **Publish** to **Hosting** all work as before.
4. `audiobook backup` (both full and `--book ID`) creates a v2 archive quickly, and `audiobook restore` restores both v2 and legacy v1 archives without affecting other **Books**.

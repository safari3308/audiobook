# Tasks 043

Gates: `gofmt -l .`, `go vet ./... && go test -race ./... && CGO_ENABLED=0 go build ./...`, `>= 80%` coverage on new/modified code. Update `HANDOFF.md` with each tick.

## PR 1: Studio SQLite Core & Publish Decoupling (`feat/043-studio-sqlite-core`)

- [x] T1 Create `internal/studiodb` (`Open`, pragmas `WAL`/`foreign_keys=ON`/`busy_timeout=5000`/`synchronous=NORMAL`/`auto_vacuum=INCREMENTAL`, `SetMaxOpenConns(1)`, schema migrations for all 8 tables + `schema_migrations`, `IncrementalVacuum`, unit tests with `>= 80%` coverage) (FR-1)
- [x] T2 Move `TextHash` into `internal/book` (re-export/call in `internal/narrate` so hashes stay byte-for-byte identical) and add `chapterStats` helper computing `paragraph_count`, `character_count`, `long_paragraph_count`, `text_hash` with unit tests (FR-2)
- [x] T3 Decouple `internal/publish` (`package.go`, `readiness.go`) and `internal/narrate` (`LoadTiming`) from direct `chapters/<cid>.json` and `timing/<cid>-PP.json` disk reads where needed so they read via `book.Store` / `narrate` helpers (keeping existing FS behavior 100% working and tests green, ready for SQLite in PR 2) (FR-5)
- [x] T4 Verify gates, commit Spec 043 docs + PR 1 code on `feat/043-studio-sqlite-core`, open PR 1, blind review, fix, merge.

## PR 2: Book Store, Narration & Auto-Migration on SQLite (`feat/043-studio-sqlite-store`)

- [x] T5 Migrate `internal/book.Store` (`Create`, `List`, `Get`, `Stats`, `Chapter`, `ChapterContent`, `Update`, `Delete`, `SetVoice`, `SetChoice`, `Edit`, `SaveText`, `SplitAt`, `SplitMany`, `SplitBulk`, `Reflow`, `Introduction`, `Cover`) plus `history` and `undo_snapshots` to `studio.db` (keeping `cover.*` on FS) and add tests proving `List`/`Stats` do not read `chapter_contents` (FR-2, FR-3) (after PR 1)
- [x] T6 Migrate `internal/narrate` `Record` and `Timing` storage to `narration_records` and `narration_parts` in `studio.db`, update `Manager.Chapters` to query indexed tables without reading `chapter_contents`, trigger `IncrementalVacuum` on audio clear/book delete (FR-4) (after T5)
- [x] T7 Implement idempotent startup auto-migration from legacy FS **Book** packages into `studio.db` with post-commit verification before cleanup, and wire `studio.db` in `cmd/audiobook` (FR-6) (after T6)
- [ ] T8 Verify gates, open PR 2, blind review, fix, merge.

## PR 3: Backup v2, Legacy v1 Restore & Setup (`feat/043-studio-sqlite-backup`)

- [ ] T9 Implement `internal/backup` format v2 (`VACUUM INTO` / per-book filtered `studio.db` + media zip) and transactional v2 + legacy v1 restore; update `internal/setup` copy & `cmd/audiobook` backup/restore wiring; add v2 & v1 backup/restore tests (FR-7) (after PR 2)
- [ ] T10 Verify all gates including `TestCommandDependenciesStaySeparated`, open PR 3, blind review, fix, merge (FR-8)

## Acceptance

- [ ] T11 **The author** walks through the 4-item acceptance checklist in `spec.md`

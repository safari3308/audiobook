# Plan 044 — Split Book and Series

## Design Summary

- **Derived Series Links:** Store `series` (name) and `seriesIndex` (float64, allowing decimals like `0.5`) on each **Book** in `studio.db` and in published `manifest.json`. Derive **Previous / Next Book** links dynamically from `(series, seriesIndex)` rather than storing cross-book IDs, so publishing, unpublishing, inserting, or deleting a **Book** never leaves dangling links.
- **Non-Destructive Split Book:** `Store.SplitBook` creates new **Books** inside a single SQLite transaction from chosen **Chapter** ranges, leaving the source **Book** untouched. **Cover** files are copied before committing and removed on rollback/error to avoid partial splits or orphaned files. Audio **Parts**, **Chunk cache**, `narration_records`, and `publish.json` are never copied.
- **Boundary Preservation:** No **Hosting** package imports `book`, `narrate`, `tts`, or `ffmpeg`. Studio's new `POST /api/studio/books/{id}/split-book` route sits inside the existing `router` (never added to `openRoutes`).

## Database Migration

- **`internal/studiodb/studiodb.go` (migration v2):**
  ```sql
  ALTER TABLE books ADD COLUMN series TEXT NOT NULL DEFAULT '';
  ALTER TABLE books ADD COLUMN series_index REAL NOT NULL DEFAULT 0;
  ```
- Existing rows receive `''` and `0` safely without data loss.

## Backend Changes (PR 1)

- `internal/studiodb/studiodb.go`, `internal/studiodb/studiodb_test.go`: Add migration v2 and verify upgrade path from v1.
- `internal/book/types.go`: Add `Series` and `SeriesIndex` to `Manifest`.
- `internal/book/db.go`: Read and write `series` and `series_index` in `books` queries.
- `internal/book/store.go`: Add `Series` and `SeriesIndex` to `MetadataUpdate` with validation (`trim`, `<= 200` runes, finite `>= 0`, normalized to `0` when `series` is empty).
- `internal/book/splitbook.go`, `internal/book/splitbook_test.go`: Implement `SplitBookRequest`, `SplitBookPart`, and `Store.SplitBook` with range checks, `SkipLeaveOut`, `AddIntroduction`, cover copy with cleanup on error, metadata/voice inheritance, formatting preservation, and atomic transaction commit.
- `internal/library/types.go`: Add `Series` and `SeriesIndex` (`omitempty`) to `Manifest`.
- `internal/publish/package.go`: Copy `Series` and `SeriesIndex` when constructing `library.Manifest`.
- `internal/server/studio/books.go`, `internal/server/studio/splitbook.go`, `internal/server/studio/splitbook_test.go`: Extend `bookSummary` and `PUT /api/studio/books/{id}`; add `POST /api/studio/books/{id}/split-book` with **Console** logging via `activity.Log`.
- `internal/server/hosting/library.go`, `internal/server/hosting/library_test.go`: Include `series` and `seriesIndex` in `libraryItem` (`GET /api/library`).

## Frontend Changes (PR 2)

- `web/src/api/books.ts`, `web/src/api/library.ts`: Add `series`, `seriesIndex`, and `splitBook` API client method and types.
- `web/src/lib/series.ts`, `web/src/lib/series.test.ts`: Pure helpers (`sortSeriesBooks`, `booksInSeries`, `seriesNeighbors`, `formatSeriesLabel`).
- `web/src/lib/splitBook.ts`, `web/src/lib/splitBook.test.ts`: Pure helpers for draft range stats (chapter/character counts), validation, and optional title-prefix suggestion (`Q.1`, `Quyển 1`, `Book 1`, `Part 1`, `Tập 1`).
- `web/src/components/SplitBookDialog.tsx`: Desktop-only modal (`>= 1024 px`) for defining/editing **Chapter** ranges, toggles (`Skip Leave out chapters`, `Add Introduction to each Book`), inline audio notice, and created-book links.
- `web/src/components/BookActionBar.tsx`: Add **Split book** trigger button.
- `web/src/components/BookMetadataForm.tsx` (and `BookDrawer.tsx`): Add `Series` and `Order (#)` inputs.
- `web/src/components/BookList.tsx`, `web/src/pages/BooksPage.tsx`, `web/src/pages/BookPage.tsx`: Show `Series #N` badges and **Series** filter/group option.
- `web/src/pages/LibraryPage.tsx`: Show `Series #N` badge on cards and filter by clicked **Series**.
- `web/src/pages/ListenBookPage.tsx`: Show `Series #N` badge and **Previous / Next Book** navigation links.
- `web/src/pages/ReadingPage.tsx`, `web/src/pages/ListenPage.tsx`: Show **Next Book in Series** link at the end of the final **Chapter**.
- `web/src/locales/{en,vi}/messages.po`: Extract and translate all new Lingui strings.

## Verification Gates

- Backend: `gofmt -l .` (empty), `go vet ./...`, `go test -race ./...`, `CGO_ENABLED=0 go build ./...`.
- Frontend: `(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep`.
- Coverage: `>= 80%` on all new/modified code.
- Boundary: `TestCommandDependenciesStaySeparated` and `signin_test.go` route walk pass.

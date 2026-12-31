# Tasks 044

Gates: `gofmt -l .`, `go vet ./...`, `go test -race ./...`, `CGO_ENABLED=0 go build ./...`, `(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep`, coverage `>= 80%` on new/modified code. Update `HANDOFF.md` with each tick.

## PR 1: Backend Series Metadata & Split Book (`feat/044-split-book-and-series-backend`)

- [x] T1 Add `studiodb` migration v2 (`series`, `series_index`), update `book.Manifest`, `internal/book/db.go`, and `book.MetadataUpdate` with validation and unit tests (FR-1, FR-8)
- [x] T2 Implement `internal/book/splitbook.go` (`Store.SplitBook` with range validation, `SkipLeaveOut`, `AddIntroduction`, cover copy + rollback cleanup, metadata/voice inheritance, formatting preservation) with unit tests `>= 80%` (FR-2) (after T1)
- [x] T3 Extend Studio `PUT /api/studio/books/{id}` and add `POST /api/studio/books/{id}/split-book` (with **Console** logging), copy `Series`/`SeriesIndex` into `library.Manifest` and `publish/package.go`, and expose them in Hosting `GET /api/library` with handler tests (FR-3, FR-4, FR-8) (after T2)
- [x] T4 Run Go gates, open PR 1, run blind review, apply fixes, merge (after T3)

## PR 2: Studio Split Book UI & Hosting Series Navigation (`feat/044-split-book-and-series-ui`)

- [x] T5 Update API types (`web/src/api/books.ts`, `web/src/api/library.ts`) and add pure helpers (`web/src/lib/series.ts`, `web/src/lib/splitBook.ts` with range stats, validation, and title-prefix suggestion) with unit tests (FR-5, FR-7)
- [x] T6 Implement Studio UI: `SplitBookDialog.tsx` wired from `BookActionBar.tsx`, `Series`/`Order (#)` inputs in `BookMetadataForm.tsx` / `BookDrawer.tsx`, `Series` badge and filter/group in `BooksPage.tsx` / `BookList.tsx`, with Vitest tests (FR-5, FR-6) (after T5)
- [x] T7 Implement Hosting UI: `Series` badge and filter on `LibraryPage.tsx`, **Previous / Next Book** on `ListenBookPage.tsx`, **Next Book in Series** at end of final **Chapter** on `ReadingPage.tsx` / `ListenPage.tsx`, with Vitest tests (FR-7) (after T5)
- [ ] T8 Extract and translate Lingui `en`/`vi` catalogs (`pnpm run i18n:extract`), verify `>= 80%` coverage on new/modified code, run all Web and Go gates, open PR 2, run blind review, apply fixes, merge (FR-9) (after T6, T7)

## Acceptance

- [ ] T9 **The author** walks through the 5-item acceptance checklist in `spec.md`

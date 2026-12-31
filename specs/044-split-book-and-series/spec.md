# Spec 044 — Split Book and Series

## Problem

Large omnibus or multi-volume ebooks imported as a single **Book** contain hundreds of **Chapters** and repeated chapter numbering across volumes. **Studio** currently has no way to divide a **Book** into separate **Books** by **Chapter** range, and **Hosting** has no **Series** metadata to keep split or related **Books** linked in reading order.

## Goals

- Allow authors to split a **Book** into multiple new **Books** by explicit **Chapter** ranges (`From Chapter A` → `To Chapter B`), with an optional title-prefix suggestion helper, leaving the source **Book** untouched.
- Add optional **Series** name and order number (`series`, `seriesIndex`, supporting decimals such as `0.5`, `1`, `2`) to **Book** metadata in **Studio** and published `manifest.json` on **Hosting**.
- Surface **Series** navigation (**Previous / Next Book**, **Series** badge and filtered view) in **Studio** and **Hosting**.

## Non-Goals

- Bulk chapter title renaming or regex find-and-replace across **Chapters** (deferred to a separate spec).
- Copying narrated audio **Parts**, **Chunk cache**, or **Publish** state during **Split Book**.
- Markdown proofreading export and re-import (deferred to Spec 045).
- Automatic deletion of the source **Book** after splitting.

## Functional Requirements

- **FR-1 (Series Metadata & Schema):** Add `series TEXT NOT NULL DEFAULT ''` and `series_index REAL NOT NULL DEFAULT 0` to `books` in `studio.db` via schema migration v2 (`internal/studiodb/studiodb.go`). Add `Series string` (`json:"series,omitempty"`) and `SeriesIndex float64` (`json:"seriesIndex,omitempty"`) to `book.Manifest`, `book.MetadataUpdate`, `library.Manifest`, **Studio** `bookSummary`, and **Hosting** `libraryItem`. Validation: trim `series`, max 200 runes; `seriesIndex >= 0` (reject negative, `NaN`, or `Inf`); when `series` is empty, normalize `seriesIndex` to `0`. Existing published packages without `series` remain valid and backward-compatible.
- **FR-2 (Split Book Domain Operation):** Add `Store.SplitBook(sourceID string, req SplitBookRequest) ([]Manifest, error)` in `internal/book/splitbook.go`.
  - `req.Parts` must contain at least 1 part; each part specifies `Title` (required, non-empty after trim), `StartChapterID`, `EndChapterID` (both must exist in the source **Book** with `startOrd <= endOrd`), and optional `Series` and `SeriesIndex`.
  - `req.SkipLeaveOut` (default `true`): omits **Chapters** whose choice is **Leave out**. Source `KindIntroduction` **Chapters** are always omitted from copied ranges.
  - `req.AddIntroduction` (default `true`): generates a fresh **Introduction** **Chapter** for each new **Book** from its new title and inherited details.
  - Each new **Book** inherits `Author`, `Language`, `SourceFormat`, `SourceFileName`, **Cover** (file copied to the new **Book** media directory), `Contributors`, `Credits`, `Voice`, `Speed`, and `VoiceName`.
  - Preserves **Chapter** text, **Formatting** (`Marks`, `quote`, `break`), and **Chapter** choice (**Narrate** / **Text only** / **Leave out**). Assigns fresh **Book** and **Chapter** IDs.
  - Never modifies or deletes the source **Book**; never copies audio **Parts**, **Chunk cache**, `narration_records`, or `publish.json`.
  - Atomic: all new **Books** commit in one SQLite transaction; if any part fails validation or produces 0 readable **Chapters**, roll back the transaction and delete any copied **Cover** files.
- **FR-3 (Studio HTTP API):**
  - Extend `PUT /api/studio/books/{id}` to accept optional `series` and `seriesIndex` fields.
  - Add `POST /api/studio/books/{id}/split-book` on the **Studio** `router` (behind the existing request check and sign-in middleware; do not modify `openRoutes`). Log a summary entry to **Console** (`activity.Log`). Return `201 Created` with `{ books: bookSummary[] }`.
- **FR-4 (Publish & Hosting API):**
  - `internal/publish/package.go` copies `Series` and `SeriesIndex` into `library.Manifest`.
  - `internal/server/hosting/library.go` includes `series` and `seriesIndex` in `GET /api/library` (`libraryItem`) and `GET /api/library/books/{id}` (`Manifest`).
- **FR-5 (Studio Split Book UI):**
  - Add a **Split book** action in `BookActionBar.tsx` that opens `SplitBookDialog.tsx` (desktop-only, minimum width `1024 px`).
  - Authors define 1..N parts by selecting `Start Chapter` and `End Chapter` (ranges can be added, removed, or reordered; defaults to sequential splitting). Each row displays editable `Title`, `Series`, `Order (#)`, plus live **Chapter** count and character count.
  - Provide an optional **Suggest from title prefixes** helper button (pure function in `web/src/lib/splitBook.ts` detecting repeated volume prefixes such as `Q.1`, `Quyển 1`, `Book 1`, `Part 1`, `Tập 1`) that populates editable draft ranges without auto-submitting.
  - Provide toggles for **Skip Leave out chapters** (checked by default) and **Add Introduction to each Book** (checked by default).
  - When the source **Book** has narrated audio, display an inline notice stating that audio is not copied to new **Books** and the source **Book** remains untouched.
  - On submit, display the created **Books** with quick navigation links and refresh the **Studio** **Book** list.
- **FR-6 (Studio Series Metadata & List):**
  - Add `Series` and `Order (#)` inputs to `BookMetadataForm.tsx` (and `BookDrawer.tsx`).
  - Show a compact `Series #N` badge on **Book** rows in `BooksPage.tsx` / `BookList.tsx`, with an option to filter or group by **Series**.
- **FR-7 (Hosting Series Navigation):**
  - Add pure helper `web/src/lib/series.ts` (`sortSeriesBooks`, `booksInSeries`, `seriesNeighbors`, `formatSeriesLabel`).
  - On `LibraryPage.tsx`: show a `Series #N` badge on **Book** cards; tapping or clicking the **Series** name filters the view to all **Books** in that **Series**, sorted by `seriesIndex` (then title).
  - On `ListenBookPage.tsx`: show a `Series #N` badge and **Previous / Next Book** links when neighboring **Books** exist in the same **Series**.
  - At the end of the final **Chapter** in `ReadingPage.tsx` / `ListenPage.tsx`: show a **Next Book in Series** link when a next **Book** is published in the **Library**.
- **FR-8 (Boundary & Backward Compatibility):** **Hosting** remains free of `ffmpeg`, `narrate`, and `tts`; `TestCommandDependenciesStaySeparated` and the `signin_test.go` route walk stay green. Existing `studio.db` databases upgrade cleanly via migration v2; existing published packages without `series` render unchanged.
- **FR-9 (Quality & i18n):** All user-facing strings use Lingui macros (`en` and `vi` catalogs updated via `pnpm run i18n:extract`); `>= 80%` test coverage on new/modified code; all Go and Web gates green.

## Author Acceptance Checklist (T9)

1. Open an existing `studio.db` and confirm migration v2 runs cleanly without losing **Books**, **Chapters**, or narration records.
2. In **Studio**, open a multi-volume **Book**, launch **Split book**, define explicit **Chapter** ranges manually (with `Series` and decimal/integer `Order`), run the split, and confirm all new **Books** inherit metadata, **Formatting**, **Cover**, and **Narrator Voice** while the source **Book** remains untouched.
3. Run **Suggest from title prefixes** on a volume-tagged **Book**, adjust the generated draft ranges, confirm **Skip Leave out chapters** and **Add Introduction to each Book** behave as configured, and verify no audio is copied.
4. Edit a **Book**'s `Series` and `Order (#)` in `BookMetadataForm`, verify `Series #N` badges appear on `BooksPage`, and confirm filtering/grouping by **Series** orders **Books** correctly.
5. **Publish** two or more **Books** in the same **Series** to **Hosting** and verify the `LibraryPage` **Series** badge/filter, `ListenBookPage` **Previous / Next Book** links, and the **Next Book in Series** link at the end of the final **Chapter**.

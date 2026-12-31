# Plan 045 — Markdown Round-trip

## Design Summary

- **Backend as Single Source of Truth:** Serialize and parse **Chapter** Markdown in Go (`internal/book/markdown.go`) so formatting normalization (`text.Normalize`), `TextHash` / `audioOutdated` checks, `Store.SaveText`, **Version** snapshots, and **Fast View** chapters all share one exact contract.
- **Lossless Round-trip Without Title Mutation:** Only `Paragraphs` are exported and replaced; `Chapter.Title` is untouched. Hard line breaks use `\` + newline (`\\\n`) to survive clipboard/LLM trailing-space trimming, and literal Markdown control characters are escaped on export and unescaped on parse.
- **Safety-First Apply:** Every paste goes through a preview step showing paragraph diff counts, inline word/character highlights, and warnings (`paragraphCountChanged`, `largeShrink`, `audioOutdated`). Apply requires a matching `base` version (`409` on conflict), runs under `h.whileIdle(id, ...)`, always creates a **Version** snapshot (`Keep: true`), marks **Introduction** as `Edited: true`, and logs `KindMarkdownApplied` to **Console**.
- **Boundary Preservation:** Zero changes to **Hosting**, `studio.db` schema, or published **Book** packages. All three new **Studio** routes sit inside the existing `router` (never added to `openRoutes`).

## Backend Changes (PR 1)

- `internal/book/markdown.go`:
  - `ExportMarkdown(paragraphs []Paragraph) string` for `KindText`, `KindHeading`, `KindQuote`, `KindBreak`, `MarkBold`, `MarkItalic`, `MarkBreak`, and escaping.
  - `ParseMarkdown(input string) ([]RawParagraph, error)` with BOM strip, `\r\n` normalization, single outer fenced-block unwrap, ATX headings, quotes, scene breaks (`---`/`***`/`___`/`⁂`), hard breaks (`\` or two trailing spaces), inline emphasis (reusing/sharing logic with `internal/importer/markdown.go` conventions), unescaping, `text.Normalize`, and empty-input error.
- `internal/book/markdown_diff.go`:
  - `MarkdownDiffRow`, `MarkdownSummary`, `MarkdownWarnings`, `MarkdownPreview` types.
  - `Store.ExportMarkdown(bookID, chapterID string) (string, string, error)` (returns Markdown and current `version`).
  - `Store.PreviewMarkdown(bookID, chapterID, markdown string) (MarkdownPreview, error)` with paragraph diff pairing and warnings (`paragraphCountChanged`, `largeShrink` > 15%, `audioOutdated` via `TextHash`).
  - `Store.ApplyMarkdown(bookID, chapterID, base, markdown string) (OpenChapter, error)` calling `SaveText` semantics with `Keep: true`, `Formatted: true`, preserved `Title`/`HeadingTitle`, and `Edited: true` for **Introduction**.
- `internal/book/markdown_test.go`: Round-trip fidelity, edge cases (overlapping marks, quotes with line breaks, escaped chars, outer code fences, empty input), diff summary/warnings, `audioOutdated` false on formatting-only edits, conflict detection, and automatic **Version** snapshot creation.
- `internal/server/studio/markdown.go`, `internal/server/studio/markdown_test.go`:
  - Register `GET /api/studio/books/{id}/chapters/{cid}/markdown`, `POST .../markdown/preview`, and `POST .../markdown/apply` (capped at `maxTextBody`).
  - Wrap apply in `h.whileIdle(id, ...)` and report `KindMarkdownApplied` to **Console**.
  - Handler tests covering happy path, `400` empty input, `409` conflict/busy, and auth/route boundary.
- `internal/server/studio/editor.go`, `internal/server/studio/activity.go`: Wire `h.registerMarkdown(mux)` and add `KindMarkdownApplied = "markdown-applied"`.

## Frontend Changes (PR 2)

- `web/src/api/books.ts` (or editor API client): Add `getChapterMarkdown`, `previewChapterMarkdown`, and `applyChapterMarkdown` with matching TypeScript types.
- `web/src/lib/markdownDiff.ts`, `web/src/lib/markdownDiff.test.ts`: Pure inline word/character diff helper and character/word counter.
- `web/src/hooks/useMarkdownRoundTrip.ts`, `web/src/hooks/useMarkdownRoundTrip.test.ts`: State, clipboard copy, dirty draft flush callback, debounced preview fetch, apply, conflict handling, and error reporting.
- `web/src/components/ReplaceMarkdownDialog.tsx`, `web/src/components/ReplaceMarkdownDialog.test.tsx`: Desktop-only modal (`>= 1024 px`) with paste textarea, summary bar, warning banners, diff list (changed-only default + **Show unchanged** toggle), inline highlights, conflict recovery, and Apply button.
- `web/src/pages/BookPage.tsx`, `web/src/pages/ChapterPage.tsx`: Add **Copy Markdown** and **Replace from Markdown…** to `Chapter actions` menu, flush dirty draft first, reload **Chapter** in Tiptap or **Fast View** after apply, and add **Console** formatting label for `markdown-applied`.
- `web/src/locales/{en,vi}/messages.po`: Extract and translate all new Lingui strings.

## Verification Gates

- Backend: `gofmt -l .` (empty), `go vet ./...`, `go test -race ./...`, `CGO_ENABLED=0 go build ./...`.
- Frontend: `(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep`.
- Coverage: `>= 80%` on all new/modified code.
- Boundary: `TestCommandDependenciesStaySeparated` and `signin_test.go` route walk pass.

# Tasks 045

Gates: `gofmt -l .`, `go vet ./...`, `go test -race ./...`, `CGO_ENABLED=0 go build ./...`, `(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep`, coverage `>= 80%` on new/modified code. Update `HANDOFF.md` with each tick.

## PR 1: Backend Markdown Round-trip & Studio API (`feat/045-markdown-round-trip-backend`)

- [x] T1 Implement `internal/book/markdown.go` (`ExportMarkdown`, `ParseMarkdown` with outer fence unwrap, escaping/unescaping, hard breaks, marks, `text.Normalize`, empty-input error) with round-trip unit tests `>= 80%` (FR-1)
- [x] T2 Implement `internal/book/markdown_diff.go` (`Store.ExportMarkdown`, `Store.PreviewMarkdown` with diff pairing and `paragraphCountChanged`/`largeShrink`/`audioOutdated` warnings, `Store.ApplyMarkdown` with `Keep: true` **Version** snapshot, `base` conflict check, and `Introduction` `Edited: true`) with unit tests `>= 80%` (FR-2, FR-3) (after T1)
- [x] T3 Add **Studio** HTTP routes in `internal/server/studio/markdown.go` (`GET .../markdown`, `POST .../markdown/preview`, `POST .../markdown/apply` wrapped in `whileIdle`), register in `editor.go`, add `KindMarkdownApplied` in `activity.go`, with handler and boundary tests (FR-4, FR-7) (after T2)
- [x] T4 Run Go gates, open PR 1, run blind review, apply fixes, merge (after T3)

## PR 2: Studio Markdown Round-trip UI (`feat/045-markdown-round-trip-ui`)

- [x] T5 Add API client methods, `web/src/lib/markdownDiff.ts` (inline word/character diff & counts), and `web/src/hooks/useMarkdownRoundTrip.ts` (copy, dirty flush, preview, apply, conflict handling) with Vitest tests (FR-5, FR-6)
- [x] T6 Build `web/src/components/ReplaceMarkdownDialog.tsx` and wire **Copy Markdown** / **Replace from Markdown…** into `Chapter actions` (`BookPage.tsx`, `ChapterPage.tsx`) for both Tiptap and **Fast View**, plus **Console** entry label for `markdown-applied`, with Vitest tests (FR-5, FR-6) (after T5)
- [ ] T7 Extract and translate Lingui `en`/`vi` catalogs (`pnpm run i18n:extract`), verify `>= 80%` coverage on new/modified code, run all Web and Go gates, open PR 2, run blind review, apply fixes, merge (FR-7, FR-8) (after T6)

## Acceptance

- [ ] T8 **The author** walks through the 5-item acceptance checklist in `spec.md`

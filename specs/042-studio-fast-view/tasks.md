# Tasks 042

Gates: `(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep`, coverage `>= 80%` on new/modified code, `gofmt -l .`, `go vet ./...`, `CGO_ENABLED=0 go build ./...`. Update `HANDOFF.md` with each tick.

## PR 1: Studio Large-Chapter Fast View (`feat/042-studio-fast-view`)

- [ ] T1 Create `web/src/lib/fastView.ts` (`FAST_VIEW_MIN_PARAGRAPHS`, `FAST_VIEW_MIN_CHARS`, `chapterMetrics`, `isLargeChapter`, `highlightRanges`) with unit tests `web/src/lib/fastView.test.ts` (FR-1, FR-4)
- [ ] T2 Add optional `debounceMs = 0` to `web/src/hooks/useChapterFind.ts` with unit tests verifying immediate input, debounced matching, instant clear, and reveal behavior (FR-4)
- [ ] T3 Create `web/src/components/editor/FastChapterView.tsx` using `@tanstack/react-virtual` (reusing `scrollElement` via `scrollMargin`, `measureElement`, `overscan`, `MarkedText` formatting, regex `<mark>` highlighting, `.find-current`, `scrollToIndex`, hover/focus-within **Split chapter here** button) (FR-3, FR-4, FR-5) (after T1)
- [ ] T4 Wire `FastChapterView`, Fast View banner (**Search & split**, **Open full editor**), **Switch back to Fast View** bar (flushing `saver.flush()`), and `splitHere` fallback into `web/src/pages/ChapterPage.tsx`; update Lingui `en`/`vi` catalogs (FR-1, FR-2, FR-5, FR-6, FR-7, FR-8) (after T2, T3)
- [ ] T5 Vitest component & integration tests (`>= 80%` coverage on new/modified code), gates (`lint`, `test`, `build` + `.gitkeep` restore, Go `gofmt`/`vet`/`build`), open PR, blind review, fixes, merge (FR-8)

## Acceptance

- [ ] T6 **The author** walks through the 4-item acceptance checklist in `spec.md`

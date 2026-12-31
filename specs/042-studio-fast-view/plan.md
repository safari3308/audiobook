# Plan 042 — Studio Large-Chapter Fast View

## Architecture

Frontend-only change inside `web/` reusing `@tanstack/react-virtual` (already in `web/package.json`). No Go backend changes.

### 1. Pure helpers — `web/src/lib/fastView.ts` (+ `fastView.test.ts`)

- Constants:
  - `FAST_VIEW_MIN_PARAGRAPHS = 400`
  - `FAST_VIEW_MIN_CHARS = 80_000`
- `chapterMetrics(blocks: readonly Block[]): { paragraphs: number; characters: number }`
  - `paragraphs`: `blocks.length`
  - `characters`: sum of `block.text.length` across all blocks
- `isLargeChapter(blocks: readonly Block[]): boolean`
  - `paragraphs >= FAST_VIEW_MIN_PARAGRAPHS || characters >= FAST_VIEW_MIN_CHARS`
- `highlightRanges(text: string, re: RegExp | null): { from: number; to: number; matched: boolean }[]`
  - Resets `re.lastIndex = 0` before iterating.
  - Guards against zero-length matches (`if (m[0] === '')`) to prevent infinite loops.
  - Returns contiguous non-overlapping segments covering `[0, text.length]`.
  - When `re` is `null` or there are no matches, returns a single `{ from: 0, to: text.length, matched: false }` segment.
  - `FastChapterView` uses `between(pieces(block.text, block.marks), seg.from, seg.to)` from `MarkedText.tsx` so bold/italic/lineBreak formatting is preserved inside and outside `<mark>`.

### 2. Debounced search — `web/src/hooks/useChapterFind.ts`

- Add optional `debounceMs = 0` parameter (e.g. `useChapterFind(bookId, texts, enabled = true, debounceMs = 0)`).
- Keep the displayed `pattern` value immediate/controlled in `FindRow` so typing never lags.
- When `debounceMs > 0` and `open` is true, debounce the effective pattern (`debouncedPattern`) by `debounceMs` before running `compileSearch` and `findMatches`. When `debounceMs <= 0` or `pattern === ''`, update synchronously (clearing search feels instant).
- Reset `step` when the effective pattern changes and bump `reveal` so the virtualizer scrolls to the first match once computed.

### 3. Virtualized view — `web/src/components/editor/FastChapterView.tsx`

- Props:
  - `blocks: Block[]`
  - `scrollElement: RefObject<HTMLDivElement | null>`
  - `find: FindMarks`
  - `reveal: number`
  - `canSplitAt: (index: number) => boolean`
  - `onSplitAt: (index: number) => void`
  - `busy: boolean`
  - `frozen: boolean`
- Uses `useVirtualizer` with:
  - `count: blocks.length`
  - `getScrollElement: () => scrollElement.current`
  - `estimateSize: () => 48`
  - `overscan: 12`
  - `measureElement`
  - `scrollMargin` measured from the list container's `offsetTop` inside `scrollElement` (re-measured via `ResizeObserver` or layout effect so `TitleLine` + banners sit above it in the same scroll container with no nested vertical scrollbars).
- On `reveal` change when `find.active !== null`, calls `virtualizer.scrollToIndex(find.active, { align: 'center' })`.
- Renders each row with matching typography (`editor.css` / Tailwind classes matching `TextEditor`), `<mark>` highlights, `.find-current` ring on `i === find.active`, and a hover/focus-within **Split chapter here** button when `canSplitAt(i)` is true.
- Follow the existing `@tanstack/react-virtual` + jsdom testing pattern from `BookList.tsx` / `AdminBooksTable.tsx` / `ChapterList.tsx` (e.g. `initialRect`).

### 4. Integration — `web/src/pages/ChapterPage.tsx`

- Compute `metrics = useMemo(() => chapterMetrics(draft.paragraphs), [draft.paragraphs])` and `large = isLargeChapter(draft.paragraphs)`.
- Maintain local `fullEditorOverride` state (default `false`; resets naturally when `ChapterView` remounts on chapter or generation change).
- `fastView = large && !fullEditorOverride`.
- Pass `fastView ? 150 : 0` as `debounceMs` to `useChapterFind`.
- Render Fast View banner when `fastView`:
  - Shows paragraph & character counts and why Fast View is active.
  - **Search & split** button calls `find.show()`.
  - **Open full editor** button sets `fullEditorOverride(true)` with a note that editing a very large Chapter may be slow.
- When `large && fullEditorOverride`, render a compact banner with **Switch back to Fast View** (calls `await saver.flush()`; switches back only if flush succeeds).
- Render `<FastChapterView ... />` when `fastView` else `<TextEditor ... />`.
- Update `splitHere(at: Cursor)` so it accepts an explicit `Cursor` and falls back to `saver.draft.paragraphs` when `editor.current` is null (Fast View).
- Define `canSplitAt(index)` reusing the same guards: not `introduction`, not `break`, not `busy`, not `frozen`, not the first non-empty block when `!draft.readAloud`, and not after the last text block if no text remains (Wait: `index > first` or `draft.readAloud` with non-empty text before it, and `index < blocks.length`).
- Ensure `TitleLine`'s `onDown` is a safe no-op when `editor.current` is null.

### 5. Pitfalls to Avoid

- **Read-aloud title offset:** `useChapterFind` includes `lead = draft.readAloud ? 1 : 0`. Pass `active: find.active !== null && find.active >= lead ? find.active - lead : null` to `FastChapterView`, matching `TextEditor`.
- **No nested vertical scrollbars:** `column` is the single `overflow-y-auto` container; `FastChapterView` uses `scrollMargin` and must NOT add `overflow-y-auto`.
- **Stateful regexes:** Always reset `re.lastIndex = 0` and guard against zero-length matches (`m[0] === ''`).
- **Build artifact cleanup:** `pnpm run build` overwrites `web/dist/.gitkeep`; always run `git checkout -- web/dist/.gitkeep`.
- **Lingui catalogs:** Extract and compile `en` and `vi` strings (`pnpm run i18n:extract`).

## Verification Gates

- `(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep`
- Coverage `>= 80%` on new/modified files (`cd web && pnpm run test:coverage`)
- `gofmt -l .`, `go vet ./...`, `CGO_ENABLED=0 go build ./...`

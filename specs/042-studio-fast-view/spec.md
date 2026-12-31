# Spec 042 — Studio Large-Chapter Fast View

## Problem

Importing an unsplit ebook can create a mega-Chapter with thousands of paragraphs or hundreds of thousands of characters. Opening that Chapter mounts Tiptap/ProseMirror over the entire document, creating tens of thousands of DOM nodes and freezing the browser before the author can search and split it into smaller Chapters.

## Goals

- Keep Studio responsive when opening very large Chapters so the author can inspect, search with regular expressions, and split them without freezing the browser.
- Avoid any backend API changes; reuse existing Studio Chapter, `split-at`, and `split-many` endpoints.
- Preserve existing Studio Chapter controls (`TitleLine`, `ChapterToolbar`, `FindRow`, `VersionsView`, `ChapterPlayer`).

## Non-Goals

- Paginated backend API for Chapter text.
- Full rich-text editing inside Fast View (authors split first or opt in to the full editor).
- Changing Hosting Reader or mobile layouts (Studio is desktop-only, `>= 1024 px`).

## Functional Requirements

- **FR-1 (Threshold):** Automatically open a Chapter in **Fast View** when `paragraphs.length >= 400` OR total character count across paragraphs `>= 80,000` (computed from the loaded `OpenChapter` blocks). Chapters below both thresholds open in the normal Tiptap editor (`TextEditor`). After a split reduces a Chapter below both thresholds (or navigates to a smaller newly created Chapter), it opens in the normal Tiptap editor automatically.
- **FR-2 (Banner & Mode Switch):** In Fast View, show a compact banner above the text stating the paragraph and character counts and explaining why Fast View is active, with:
  - Primary action **Search & split** (opens `FindRow` and focuses its regex input).
  - Secondary action **Open full editor** (opts in to mounting Tiptap for the current open view, with a clear note that editing a very large Chapter may be slow). Leaving the Chapter and returning resets to Fast View if it is still large.
  - When overridden into the full editor on a large Chapter, show a compact bar/button **Switch back to Fast View** (flushes any pending save first; stays in the full editor if save fails).
- **FR-3 (Virtualized Rendering):** Render paragraphs with `@tanstack/react-virtual` (reusing `ChapterPage`'s existing `column` scroll container — no nested vertical scrollbars) with dynamic height measurement (`measureElement`) and overscan. Preserve visual fidelity for `heading`, `quote`, `break` (`<SceneBreak />`), `text`, and inline `bold`/`italic`/`lineBreak` marks (`MarkedText` / `pieces`).
- **FR-4 (Regex Search & Highlight):** Keep `FindRow` (`Cmd/Ctrl+F`, regex, Next/Prev, `Split at all matches (N)`). When Fast View is active, debounce regex compilation/matching by ~150 ms so typing stays responsive on tens of thousands of paragraphs. Render `<mark>` highlights and `.find-current` ring only on currently visible virtualized rows. Stepping Next/Prev or changing the pattern scrolls the virtualizer (`scrollToIndex`) to the active paragraph.
- **FR-5 (Per-Paragraph Split):** On each valid paragraph row in Fast View, provide a hover/focus-within **Split chapter here** action button that calls `booksApi.splitAt` at the start of that paragraph (`before: ''`). Follow the same guard rules as `TextEditor` (disabled/hidden on `Introduction` chapters, on `break` blocks, on the first non-empty paragraph when `readAloud` is false, and while `busy` or `frozen`).
- **FR-6 (Preserved Studio Controls):** Keep `TitleLine` (editable title, read-aloud toggle, autosave), `ChapterToolbar` (`Narrate`, `Versions`, `Reflow`, `Merge`, `Leave out`, `Delete`), `VersionsView`, `ChapterPlayer`, conflict/empty/undo-split banners, and keyboard navigation (`Cmd/Ctrl+F`).
- **FR-7 (Frontend-Only):** No backend Go API changes; reuse `GET /api/studio/books/{id}/chapters/{cid}`, `POST .../split-at`, and `POST .../split-many`.
- **FR-8 (Quality & i18n):** All user-facing strings wrapped in Lingui macros (`en` and `vi` catalogs updated via `pnpm run i18n:extract`); `>= 80%` test coverage on new/modified code; ESLint, Vitest, `pnpm run build` + `git checkout -- web/dist/.gitkeep`, and Go gates green.

## Author Acceptance Checklist (T6)

1. Open a Chapter with `>= 400` paragraphs or `>= 80,000` characters in Studio: verify Fast View opens smoothly with the paragraph/character count banner, without mounting Tiptap.
2. Click **Search & split**, type a regex pattern matching chapter headings, step Next/Prev, verify `<mark>` highlights and `.find-current` scroll cleanly to matches, and run **Split at all matches**.
3. Use **Split chapter here** on an individual paragraph row and verify a new Chapter is created starting at that paragraph; verify chapters below the threshold open in the normal Tiptap editor.
4. Click **Open full editor** on a large Chapter, verify Tiptap mounts and **Switch back to Fast View** appears; switch back (confirming pending edits flush) and verify returning to the Chapter later starts in Fast View again.

# Spec 045 — Markdown Round-trip

## Problem

Authors want to proofread imported **Chapters** for spelling and punctuation in external LLM chats (such as Gemini) without losing **Formatting** (bold, italic, quotes, headings, **Scene breaks**, line breaks) or risking silent truncation and corruption. Copying plain text from the editor strips **Formatting**, and pasting raw text back offers no paragraph-level diff, truncation check, or guaranteed undo snapshot.

## Goals

- Provide one-click **Copy Markdown** of the open **Chapter**'s body (`Paragraphs` only; `Chapter.Title` untouched) to the clipboard.
- Provide a **Replace from Markdown…** dialog in **Studio** to paste proofread Markdown back, inspect a paragraph-level diff with safety warnings, and apply it with an automatic **Version** snapshot for undo.
- Work identically in both the Tiptap editor and **Fast View**, and for **Introduction**, **Text only**, and **Leave out** **Chapters**.

## Non-Goals

- Multi-chapter or whole-**Book** Markdown round-trip.
- Automatic chunking of very long **Chapters** inside the dialog (use existing **Split**).
- Editing `Chapter.Title` from Markdown or bundling hardcoded LLM prompts into the copied Markdown.
- Any changes to **Hosting**, `studio.db` schema, or published **Book** packages.

## Functional Requirements

- **FR-1 (Markdown Serialization & Parsing — Backend Go):** Implement pure Go round-trip in `internal/book/markdown.go`.
  - **Export (`Paragraphs → Markdown`):**
    - `KindText` paragraphs separated by `\n\n`.
    - `KindHeading` as `## <text>` (no **Marks**).
    - `KindQuote` as `> <text>` (every hard-break continuation line prefixed with `> `).
    - `KindBreak` (**Scene break**) as `---`.
    - **Marks:** `MarkBold` as `**...**`, `MarkItalic` as `*...*`, combined bold+italic as `***...***` (splitting overlapping **Marks** cleanly on boundaries), and `MarkBreak` as `\` + newline (`\\\n`) so external tools cannot silently strip trailing spaces.
    - Escape literal `*`, `\`, and leading `#`, `>`, list markers, or scene-break lines in `KindText` so unedited round-trip is lossless.
  - **Parse (`Markdown → []RawParagraph`):**
    - Strip UTF-8 BOM and normalize `\r\n` to `\n`.
    - If the entire trimmed input is wrapped in a single outer fenced code block (```` ```markdown ... ``` ````, ```` ```md ... ``` ````, or ```` ``` ... ``` ````), strip that outer fence automatically instead of dropping its content.
    - Parse ATX headings (`#`..`######`) → `KindHeading` (**Marks** stripped), `>` lines → `KindQuote`, `---`/`***`/`___`/`⁂` → `KindBreak`, trailing `\` or two trailing spaces → `MarkBreak`, bold/italic delimiters (ignoring intra-word `_` and URLs), and unescape `\*`, `\_`, `\\`, `\#`, `\>`.
    - Normalize **Marks** via `text.Normalize`.
    - Reject empty or whitespace-only input yielding 0 paragraphs (`400 Bad Request`).
    - Never modify `Chapter.Title`.
- **FR-2 (Preview Diff & Safety Warnings):** Add `Store.PreviewMarkdown(bookID, chapterID, markdown)` in `internal/book/markdown_diff.go`. It parses the input, diffs it against the current **Chapter**'s paragraphs, and returns:
  - Summary counts: `unchanged`, `modified`, `added`, `removed`, `beforeParagraphs`, `afterParagraphs`, `beforeChars`, `afterChars`, and `changed`.
  - Safety warnings:
    - `paragraphCountChanged`: `beforeParagraphs != afterParagraphs`.
    - `largeShrink`: total characters decreased by more than 15%.
    - `audioOutdated`: the **Chapter** currently has narrated audio and `TextHash` will change (**Formatting**-only edits keep `audioOutdated: false`).
  - Ordered paragraph diff list (`unchanged` | `modified` | `added` | `removed`), pairing adjacent replaced paragraphs as `modified`.
- **FR-3 (Apply with Conflict Check, Version Snapshot & Console Log):** Add `Store.ApplyMarkdown(bookID, chapterID, base, markdown)` in `internal/book/markdown_diff.go`.
  - Validates non-empty paragraphs and calls `SaveText` semantics with `Base: base`, current `Title` and `HeadingTitle` preserved, `Keep: true` (always creates a **Version** snapshot before overwriting), and `Formatted: true`.
  - Marks **Introduction** **Chapters** as `Edited: true` (same as manual editing).
  - Returns the updated `OpenChapter` (or `409 Conflict` with `{"error", "current"}` when `base` is stale).
- **FR-4 (Studio HTTP API):** Register three routes on the **Studio** `router` (inside the existing request check and Admin sign-in middleware; never added to `openRoutes`), with request bodies capped at `maxTextBody` (32 MiB):
  - `GET /api/studio/books/{id}/chapters/{cid}/markdown`
  - `POST /api/studio/books/{id}/chapters/{cid}/markdown/preview`
  - `POST /api/studio/books/{id}/chapters/{cid}/markdown/apply` (wrapped in `h.whileIdle(id, ...)` to prevent racing with a **Narration Job** or **Publish**; logs `KindMarkdownApplied = "markdown-applied"` to **Console**).
- **FR-5 (Studio UI Entry Points & Dirty Draft Flush):**
  - Add **Copy Markdown** and **Replace from Markdown…** to the `Chapter actions` menu.
  - Before copying or opening the dialog, flush any unsaved Tiptap editor draft so the backend always has the latest text.
  - **Copy Markdown** writes pure Markdown to the clipboard and shows brief confirmation feedback.
- **FR-6 (Replace from Markdown Dialog):**
  - Desktop-only modal (`>= 1024 px`) with a paste textarea showing live character and word counts.
  - Preview trigger (auto-debounced or button) calling the preview endpoint.
  - Summary counts (`unchanged`, `modified`, `added`, `removed`) and character delta (`beforeChars → afterChars`).
  - Prominent warning banners for `paragraphCountChanged`, `largeShrink`, and `audioOutdated`.
  - Paragraph diff list defaulting to changed paragraphs only (with a **Show unchanged** toggle) and inline word/character highlighting.
  - **Apply** button disabled when input is empty or `changed == false`.
  - On success, reloads the **Chapter** in either the Tiptap editor or **Fast View**. On `409 Conflict`, presents conflict recovery without losing pasted text.
- **FR-7 (Boundary & Compatibility):** **Hosting** remains untouched (`TestCommandDependenciesStaySeparated` and the `signin_test.go` route walk stay green). No `studio.db` schema changes.
- **FR-8 (Quality & i18n):** All user-facing strings use Lingui macros (`en` source, `vi` catalog updated via `pnpm run i18n:extract`); `>= 80%` test coverage on new/modified code; all Go and Web gates green.

## Author Acceptance Checklist (T8)

1. Export a **Chapter** containing bold, italic, bold+italic, quote, heading, **Scene break**, line breaks, and literal `*`/`#`/`>` characters via **Copy Markdown**, paste it straight back into **Replace from Markdown…**, and confirm 0 changes and lossless **Formatting**.
2. Wrap proofread Markdown in ```` ```markdown ... ``` ```` (as Gemini often returns), fix a few typos, paste it into the dialog, verify the outer fence is stripped, review inline word/character diff highlights, and apply cleanly.
3. Paste a truncated response (> 15% shorter with fewer paragraphs) into a narrated **Chapter** and verify `paragraphCountChanged`, `largeShrink`, and `audioOutdated` warnings appear; also verify a **Formatting**-only edit does **not** trigger `audioOutdated`.
4. After applying changes, verify a **Version** snapshot was automatically created and can be restored, and that a `markdown-applied` entry appears in the **Console**.
5. Test both **Copy Markdown** and **Replace from Markdown…** on a large **Chapter** in **Fast View** (without mounting Tiptap) and on an **Introduction** **Chapter** (confirming `Edited` becomes `true` and `Chapter.Title` is unchanged).

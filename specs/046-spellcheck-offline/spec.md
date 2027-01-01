# Spec 046 — Offline EN/VI Spell Check

## Problem

Authors import English and Vietnamese ebooks (often OCR'd or translated) into **Studio** and need a fast, offline way to scan an entire **Book** for typos, invalid Vietnamese syllables, broken diacritics, and common typo pairs before narration. Browser-native `spellcheck="true"` cannot scan across **Chapters**, lacks per-**Book** custom dictionaries for character and place names, and has weak Vietnamese support.

## Goals

- Provide a Pure-Go, offline **Spell Check** engine (`internal/spellcheck`, **Studio** binary only) supporting English and Vietnamese (see ADR-0019).
- Scan an entire **Book** on demand in under a second (skipping **Leave out** **Chapters** by default) and live-check the open **Chapter** in TipTap.
- Define the shared `SpellIssue` data contract and **Spell Check** UI (**BottomPanel** tab + TipTap ProseMirror decorations) that **Context Proofread** (Spec 047) will plug into.
- Store **Book Dictionary** and **Studio Dictionary** entries in `studio.db` so character names and recurring terms are never repeatedly flagged.

## Non-Goals

- Contextual real-word Vietnamese proofreading (covered by **Context Proofread**, Spec 047).
- Automatic text replacement without author confirmation.
- Strict enforcement of one Vietnamese tone-placement style (`hòa`/`hoà`) or `i`/`y` convention by default.
- Any changes to **Hosting** binary, routes, database, or published **Book** packages.

## Functional Requirements

- **FR-1 (Pure-Go Offline Engine — `internal/spellcheck`):**
  - **English:** Permissive-licensed embedded wordlist (MIT/BSD/SCOWL, compressed) + basic affix/inflection rules + SymSpell edit-distance suggestion generator.
  - **Vietnamese:** Deterministic syllable phonotactic validator (onset, medial, nucleus, coda, tone rules — catches 100% of malformed syllables, double vowels, bad diacritics, and OCR garbage) + permissive-licensed embedded Vietnamese compound wordlist + curated JSON table of common confusion pairs (e.g., `sử lý` → `xử lý`, `sắc xuất` → `xác suất`, `chỉnh chu` → `chỉn chu`).
  - **Variant Tolerance:** Accept both old and new Vietnamese tone placement (`hòa`/`hoà`, `thúy`/`thuý`) and `i`/`y` variants (`kĩ`/`kỹ`, `bác sĩ`/`bác sỹ`) by default.
  - **Mixed Language:** Support `allowEnglish` (default `true` for Vietnamese **Books**) so embedded English terms are checked against the English wordlist instead of flagged as invalid Vietnamese.
  - **Auto-Skip:** Skip URLs, emails, pure numbers, Roman numerals, and empty/whitespace tokens.
  - **Licensing:** Only permissive licenses (MIT/BSD/CC0/Public Domain); total embedded assets ~0.6–1 MB gzipped; record attributions in `web/public/third-party-notices.txt` (or repo notices).
- **FR-2 (Shared `SpellIssue` Contract):** Define one JSON contract reused by Spec 046 and Spec 047:
  - `id`: stable string identifier for UI deduplication and actions.
  - `chapterId`: target **Chapter** ID.
  - `paragraphIndex`: 0-based paragraph index.
  - `start`, `end`: UTF-16 or rune offsets (explicitly documented and consistent between Go and TipTap) within the paragraph text.
  - `original`: exact matched substring.
  - `suggestions`: ordered `string[]` of replacement candidates.
  - `reason`: concise explanation string (optional for plain unknown words, present for confusion/LLM findings).
  - `source`: `"offline" | "llm"`.
  - `kind`: `"spelling" | "syllable" | "confusion" | "ocr" | "punctuation"`.
- **FR-3 (`studio.db` Migration v3 & Backup v2):**
  - Add migration v3 in `internal/studiodb/studiodb.go`:
    - `book_dictionary (book_id TEXT NOT NULL, word TEXT NOT NULL, created_at TEXT NOT NULL, PRIMARY KEY (book_id, word), FOREIGN KEY (book_id) REFERENCES books(id) ON DELETE CASCADE)`
    - `studio_dictionary (word TEXT PRIMARY KEY, created_at TEXT NOT NULL)`
    - `ALTER TABLE books ADD COLUMN allow_english INTEGER NOT NULL DEFAULT 1;`
  - Update **Backup**/**Restore** v2 (`internal/backup/sqlite.go`) to include `book_dictionary` and `allow_english` for exported/restored **Books**.
  - Never include dictionary data in published **Book** packages.
- **FR-4 (Studio HTTP API):** Register routes on the **Studio** `router` inside the existing request check and Admin sign-in middleware (never added to `openRoutes`):
  - `POST /api/studio/books/{id}/spellcheck` — scans the whole **Book** (optional `includeExcluded` query/body param, default `false`); returns grouped counts and `issues`.
  - `POST /api/studio/books/{id}/chapters/{cid}/spellcheck` — checks one **Chapter** (accepts optional unsaved draft paragraphs or reads the saved **Chapter** from `studio.db`).
  - `POST /api/studio/books/{id}/chapters/{cid}/spellcheck/apply-all` — batch-applies accepted replacements with `base` version conflict check (`409 Conflict` when stale), wrapped in `h.whileIdle(id, ...)`, creating an automatic **Version** snapshot (`Keep: true`) and preserving **Formatting** **Marks**.
  - `GET/POST/DELETE /api/studio/books/{id}/dictionary` — manage **Book Dictionary** entries and the `allowEnglish` toggle.
  - `GET/POST/DELETE /api/studio/dictionary` — manage **Studio Dictionary** entries.
- **FR-5 (Studio Spell Check Bottom Panel Tab):**
  - Add a dedicated **Spell Check** tab in `BottomPanel` beside **Console** and **Problems** (keeping **Problems** focused on structural/narration issues).
  - Include a **Spell Check Book** button, filter controls (`All | Spelling | Context`, plus toggle to include **Leave out** **Chapters**), and results grouped by **Chapter**.
  - Clicking an issue opens that **Chapter** and scrolls/highlights the paragraph and word (works in both TipTap and **Fast View**).
  - Provide quick actions per row: **Accept** (first/chosen suggestion), **Ignore** (session), **Add to Book dictionary**, and **Add to Studio dictionary**.
- **FR-6 (TipTap Inline Decorations & Editing):**
  - Add a TipTap ProseMirror Decoration extension rendering inline underlines (red for `source: "offline"`, reserving a distinct amber/blue style for `source: "llm"`).
  - Run live debounced **Spell Check** on the open **Chapter** when editing in TipTap (never modifying text automatically).
  - Clicking an underlined span opens a popover with suggestions, reason (if any), **Ignore**, **Add to Book dictionary**, and **Add to Studio dictionary**.
  - Single **Accept** edits TipTap in-place, preserving **Formatting** **Marks** and normal Undo (`Cmd/Ctrl+Z`).
  - **Accept all** for a **Chapter** creates an automatic **Version** snapshot before applying.
  - **Fast View** **Chapters** skip mounting TipTap and display/jump to issues via the **Spell Check** tab.
- **FR-7 (Boundary & Compatibility):** **Hosting** remains completely untouched (`TestCommandDependenciesStaySeparated` and `signin_test.go` route walk stay green).
- **FR-8 (Quality & i18n):** All user-facing strings use Lingui macros (`en` source, `vi` catalog updated via `pnpm run i18n:extract`); `>= 80%` test coverage on new/modified code; all Go and Web gates green.

## Author Acceptance Checklist (T9)

1. Import or open a Vietnamese **Book** containing invalid syllables (`ngườii`, `trưòmg`), a confusion pair (`sử lý`), a dual-tone word (`hòa`/`hoà`), an `i`/`y` variant (`kĩ`/`kỹ`), and an English term (`API`). Verify only `ngườii`, `trưòmg`, and `sử lý` are flagged while `hòa`/`hoà`, `kĩ`/`kỹ`, and `API` are accepted.
2. Disable **Allow English words** on that **Book** and re-run **Spell Check**; verify `API` is now flagged. Re-enable it and confirm `API` clears.
3. Click **Add to Book dictionary** on a character name and **Add to Studio dictionary** on a recurring term; verify neither is flagged again across re-scans and **Studio** restarts, and confirm **Book Dictionary** entries survive **Backup**/**Restore**.
4. Run **Spell Check Book** on a **Book** with a **Leave out** **Chapter**; verify results group by **Chapter** in the **Spell Check** tab, **Leave out** **Chapters** are skipped by default, and clicking an issue jumps to the exact word in both TipTap and **Fast View**.
5. Accept a single suggestion inside formatted (bold/italic) text and confirm **Formatting** is preserved and `Cmd/Ctrl+Z` undoes it; run **Accept all** on a **Chapter** and confirm an automatic **Version** snapshot is created and restorable.

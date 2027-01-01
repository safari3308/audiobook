# Plan 046 — Offline EN/VI Spell Check

## Design Summary

- **Pure-Go Studio-Only Engine:** Build `internal/spellcheck` with zero CGo and permissive-licensed embedded wordlists (~0.6–1 MB gzipped) so **Studio** stays single-binary and **Hosting** stays untouched.
- **Deterministic VI + SymSpell EN:** Combine English wordlist/affix/SymSpell lookup with Vietnamese phonotactic syllable validation, compound wordlist lookup, and a curated confusion-pair JSON table. Default to accepting both tone-placement conventions, `i`/`y` variants, and parallel English words inside Vietnamese **Books**.
- **Shared Contract for Spec 047:** Export `SpellIssue` (`source: "offline" | "llm"`, `kind`, `suggestions`, `reason`) from both backend and frontend types so Spec 047 (**Context Proofread**) renders in the exact same **Spell Check** tab and TipTap decoration layer.
- **SQLite Persistence:** Add `studio.db` migration v3 (`book_dictionary`, `studio_dictionary`, `books.allow_english`) and wire `book_dictionary` + `allow_english` into **Backup**/**Restore** v2.

## Backend Changes (PR 1)

- `internal/spellcheck/`:
  - `types.go`: `SpellIssue`, `CheckOptions`, `CheckResult`, `BookSpellSummary`.
  - `english.go`: embedded permissive EN wordlist loader, basic suffix/inflection checks, SymSpell edit-distance-1/2 suggestion generator.
  - `vietnamese.go`: deterministic syllable phonotactics validator (tone/onset/medial/nucleus/coda), permissive VI compound wordlist loader, confusion-pair matcher, dual tone-placement and `i`/`y` acceptance.
  - `tokenize.go`: Unicode-aware tokenizer skipping URLs, emails, numbers, Roman numerals, and preserving exact offsets.
  - `checker.go`: unified `Checker.CheckParagraph(text, opts)` and `Checker.CheckParagraphs(paragraphs, opts)` applying **Book Dictionary**, **Studio Dictionary**, and `allowEnglish`.
  - `data/`: compressed permissive wordlists (`en_words.txt.gz`, `vi_words.txt.gz`, `vi_confusions.json`) with license notices recorded in `web/public/third-party-notices.txt`.
  - `spellcheck_test.go`: unit tests covering EN/VI accuracy, edge cases, mixed-language mode, URL/number skipping, custom dictionaries, and benchmark verifying fast whole-**Book** speed.
- `internal/studiodb/studiodb.go` (+ tests): migration v3 adding `book_dictionary`, `studio_dictionary`, and `books.allow_english`.
- `internal/backup/sqlite.go` (+ tests): include `book_dictionary` and `allow_english` in **Backup**/**Restore** v2.
- `internal/book/dictionary.go` (+ tests): store methods for **Book Dictionary**, **Studio Dictionary**, `allowEnglish`, and batch `ApplySpellReplacements` (preserving **Formatting** **Marks**, `base` version check, `Keep: true` **Version** snapshot).
- `internal/server/studio/spellcheck.go` (+ tests): register whole-**Book** spellcheck, single-**Chapter** spellcheck, `apply-all` (wrapped in `h.whileIdle`), and **Book**/**Studio Dictionary** routes on `router` (never in `openRoutes`).

## Frontend Changes (PR 2)

- `web/src/api/spellcheck.ts`: typed client functions and `SpellIssue` types matching backend JSON.
- `web/src/lib/spellcheck.ts` (+ tests): issue grouping, filtering (`All | Spelling | Context`), offset mapping between paragraph text and ProseMirror positions, and session-ignore helpers.
- `web/src/extensions/spellcheck.ts`: TipTap ProseMirror Decoration plugin (red underline for `"offline"`, reserved amber/blue class for `"llm"`, click handler reporting clicked issue and anchor rect).
- `web/src/hooks/useSpellcheck.ts` (+ tests): live debounced **Chapter** checking, whole-**Book** scan state, dictionary CRUD, `allowEnglish` toggle, single **Accept** (via TipTap transaction preserving **Formatting** and Undo), **Accept all** (calling backend with `Version` snapshot).
- `web/src/components/SpellCheckPanel.tsx` (+ tests): **Spell Check** bottom tab body (toolbar, **Spell Check Book** button, filters, **Chapter**-grouped virtualized/capped list, quick action buttons).
- `web/src/components/SpellIssuePopover.tsx` (+ tests): inline popover showing suggestions, optional `reason`, **Ignore**, **Add to Book dictionary**, and **Add to Studio dictionary**.
- `web/src/components/BottomPanel.tsx`, `web/src/hooks/usePanelLayout.ts`, `web/src/pages/BookPage.tsx`, `web/src/pages/ChapterPage.tsx`: add `spellcheck` tab beside `console` and `problems`, wire TipTap decoration & popover, and wire **Fast View** jump support.
- `web/src/locales/{en,vi}/messages.po`: extract and translate all new Lingui strings.

## Verification Gates

- Backend: `gofmt -l .` (empty), `go vet ./...`, `go test -race ./...`, `CGO_ENABLED=0 go build ./...`.
- Frontend: `(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep`.
- Coverage: `>= 80%` on all new/modified code.
- Boundary: `TestCommandDependenciesStaySeparated` and `signin_test.go` route walk pass.

# Tasks 046

Gates: `gofmt -l .`, `go vet ./...`, `go test -race ./...`, `CGO_ENABLED=0 go build ./...`, `(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep`, coverage `>= 80%` on new/modified code. Update `HANDOFF.md` with each tick.

## PR 1: Backend Offline Spell Check, Dictionaries & Studio API (`feat/046-spellcheck-offline-backend`)

- [x] T1 Create `internal/spellcheck` (`types.go`, `tokenize.go`, `english.go`, `vietnamese.go`, `checker.go`) with permissive-licensed embedded wordlists and confusion pairs, update license notices, and add unit tests + benchmark `>= 80%` (FR-1, FR-2)
- [x] T2 Add `studio.db` migration v3 (`book_dictionary`, `studio_dictionary`, `books.allow_english`), update **Backup**/**Restore** v2 in `internal/backup/sqlite.go`, and add store methods in `internal/book/dictionary.go` including batch `ApplySpellReplacements` with `Keep: true` **Version** snapshot and `base` conflict check (FR-3) (after T1)
- [x] T3 Add **Studio** HTTP routes in `internal/server/studio/spellcheck.go` (whole-**Book** scan, single-**Chapter** check, `apply-all` wrapped in `whileIdle`, **Book**/**Studio Dictionary** CRUD) with handler and boundary tests (FR-4, FR-7) (after T2)
- [x] T4 Run Go gates, open PR 1, run blind review, apply fixes, merge (after T3) — PR #122 merged (`344a470`)

## PR 2: Studio Spell Check UI & TipTap Decorations (`feat/046-spellcheck-offline-ui`)

- [x] T5 Add `web/src/api/spellcheck.ts`, `web/src/lib/spellcheck.ts`, and `web/src/hooks/useSpellcheck.ts` with Vitest tests `>= 80%` (FR-2, FR-5, FR-6) (after T4)
- [x] T6 Build `web/src/extensions/spellcheck.ts` (ProseMirror Decorations for `"offline"` and reserved `"llm"` styles), `SpellIssuePopover.tsx`, and `SpellCheckPanel.tsx` with Vitest tests (FR-5, FR-6) (after T5)
- [x] T7 Wire the **Spell Check** tab into `BottomPanel.tsx`, `usePanelLayout.ts`, `BookPage.tsx`, and `ChapterPage.tsx` (TipTap + **Fast View** jump support), extract and translate Lingui `en`/`vi` catalogs (`pnpm run i18n:extract`) (FR-5, FR-6, FR-8) (after T6)
- [ ] T8 Run all Web and Go gates, verify `>= 80%` coverage and boundary tests, open PR 2, run blind review, apply fixes, merge (FR-7, FR-8) (after T7) — PR pending review

## Acceptance

- [ ] T9 **The author** walks through the 5-item acceptance checklist in `spec.md`

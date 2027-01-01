# Tasks 047

Depends on **Spec 046** (`SpellIssue` contract, **Spell Check** bottom tab, and TipTap decoration layer).
Gates: `gofmt -l .`, `go vet ./...`, `go test -race ./...`, `CGO_ENABLED=0 go build ./...`, `(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep`, coverage `>= 80%` on new/modified code. Update `HANDOFF.md` with each tick.

## PR 1: Backend LLM Settings, Proofread Engine, Cache & SSE API (`feat/047-context-proofread-backend`)

- [x] T1 Add `llmUrl`, `llmToken`, `llmModel` settings and validators to `internal/config/studio/settings.go` with unit tests `>= 80%` (FR-1)
- [x] T2 Add `studio.db` migration v4 (`proofread_cache` table) in `internal/studiodb/studiodb.go` with migration tests (FR-5) (after T1)
- [x] T3 Implement `internal/proofread` (`client.go`, `prompt.go`, `verify.go`, `cache.go`) with mocked `httptest.Server` tests covering batching, strict span verification, cancellation, cache hits/misses, force re-check, and dismiss (FR-2, FR-3, FR-4, FR-5) (after T2)
- [x] T4 Add **Studio** HTTP routes in `internal/server/studio/proofread.go` (`/api/studio/llm/check`, start/cancel/get proofread, dismiss) wired to SSE (`events.go`) and **Console**, with handler and boundary tests (FR-1, FR-4, FR-6, FR-8) (after T3)
- [x] T5 Run Go gates, open PR 1, run blind review, apply fixes, merge (after T4)

## PR 2: Studio Context Proofread UI (`feat/047-context-proofread-ui`)

- [x] T6 Add `web/src/api/proofread.ts`, `web/src/hooks/useProofread.ts`, and `web/src/components/LlmSettingsSection.tsx` with Vitest tests `>= 80%` (FR-1, FR-7) (after T5)
- [x] T7 Integrate **Context Proofread**, **Force re-check**, **Cancel**, batch progress, unconfigured-LLM hint, `reason` display, and **Dismiss** into `SpellCheckPanel.tsx`, `SpellIssuePopover.tsx`, and `ChapterPage.tsx`; extract and translate Lingui `en`/`vi` catalogs (`pnpm run i18n:extract`) (FR-7, FR-8) (after T6)
- [~] T8 Run all Web and Go gates, verify `>= 80%` coverage and boundary tests, open PR 2, run blind review, apply fixes, merge (FR-8) (after T7)

## Acceptance

- [ ] T9 **The author** walks through the 5-item acceptance checklist in `spec.md`

# Plan 047 — Context Proofread (Optional LLM)

## Design Summary

- **Vendor-Neutral OpenAI-Compatible Client:** One Pure-Go client in `internal/proofread` talks to any OpenAI-compatible `POST /v1/chat/completions` endpoint (Ollama, LM Studio, OpenAI, OpenRouter, Gemini OpenAI-compatible) using existing Studio settings patterns (`llmUrl`, `llmToken`, `llmModel`).
- **Safety Through Span Verification:** Prompt strictly forbids style rewrites; Go verifier drops any suggestion not matching verbatim inside the target paragraph or exceeding length-delta limits.
- **Cost & Speed Control:** Cache verified findings in `studio.db` per `(book_id, chapter_id, paragraph_hash, llm_model)` so edits only re-check modified paragraphs.
- **Unified UI:** Plugs straight into Spec 046's `SpellIssue` model, **Spell Check** bottom tab (`Context` filter), TipTap decoration extension, and **Accept** / **Accept all** safety flows.

## Backend Changes (PR 1)

- `internal/config/studio/settings.go` (+ tests): add `SettingLLMURL`, `SettingLLMToken`, `SettingLLMModel` and validators (reusing URL/token/model validation helpers; never logging or returning `llmToken`).
- `internal/studiodb/studiodb.go` (+ tests): migration v4 adding `proofread_cache` table with `ON DELETE CASCADE` on chapters.
- `internal/proofread/`:
  - `client.go`: OpenAI-compatible Chat Completions client (optional Bearer auth, timeout/cancel, defensive JSON parser).
  - `prompt.go`: strict EN/VI proofreading system/user prompt builder and paragraph batcher (~2,500 chars/batch).
  - `verify.go`: verbatim span verification, length-delta guardrails, offset mapping into `spellcheck.SpellIssue` (`source: "llm"`).
  - `cache.go`: SQLite cache read/write/dismiss operations keyed by `(book_id, chapter_id, paragraph_hash, llm_model)`.
  - `proofread_test.go`: mocked `httptest.Server` tests covering batching, cancellation, hallucination rejection, code-fence stripping, cache hits/misses, force re-check, and dismiss.
- `internal/server/studio/proofread.go` (+ tests): register `POST /api/studio/llm/check`, `POST/DELETE/GET /api/studio/books/{id}/chapters/{cid}/proofread`, and `POST .../proofread/dismiss` on `router` (never in `openRoutes`); stream batch progress/issues via `internal/server/studio/events.go` and log entries to **Console**.

## Frontend Changes (PR 2)

- `web/src/api/proofread.ts`: typed client functions for LLM check, start/cancel proofread, load cache, and dismiss suggestion.
- `web/src/hooks/useProofread.ts` (+ tests): manages SSE subscription for proofread events, batch progress (`Batch X / Y`), cache hydration on **Chapter** open, force re-check, cancellation, dismiss, and unconfigured-LLM state.
- `web/src/components/LlmSettingsSection.tsx` (+ tests): Studio Settings form section for `llmUrl`, `llmToken` (write-only/masked), `llmModel`, and **Test connection** button.
- `web/src/components/SpellCheckPanel.tsx`, `web/src/components/SpellIssuePopover.tsx`, `web/src/pages/ChapterPage.tsx`: add **Context Proofread** / **Force re-check** / **Cancel** controls, batch progress bar, unconfigured-LLM hint, and LLM `reason` + **Dismiss** handling; merge `"llm"` issues seamlessly into the existing `Context` filter and **Accept** / **Accept all** flows.
- `web/src/locales/{en,vi}/messages.po`: extract and translate all new Lingui strings.

## Verification Gates

- Backend: `gofmt -l .` (empty), `go vet ./...`, `go test -race ./...`, `CGO_ENABLED=0 go build ./...`.
- Frontend: `(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep`.
- Coverage: `>= 80%` on all new/modified code.
- Boundary: `TestCommandDependenciesStaySeparated` and `signin_test.go` route walk pass.

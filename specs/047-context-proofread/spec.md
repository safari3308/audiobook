# Spec 047 — Context Proofread (Optional LLM)

## Problem

Offline **Spell Check** (Spec 046) catches invalid syllables, typos, and known confusion pairs quickly across a whole **Book**, but cannot catch context-dependent Vietnamese and English errors where every word is dictionary-valid (such as `sử lý`/`xử lý`, `truyện`/`chuyện`, `sắc xuất`/`xác suất`, or subtle OCR substitutions like `1`/`l` and `rn`/`m`). Authors want optional per-**Chapter** contextual proofreading that returns targeted suggestions inside the exact same **Spell Check** UI without risking silent style rewrites or lost **Formatting**.

## Goals

- Add an optional OpenAI-compatible Chat Completions client (`POST /v1/chat/completions`) configured in **Studio** settings (`llmUrl`, `llmToken`, `llmModel`), working with local servers (Ollama, LM Studio) and cloud endpoints alike.
- Run per-**Chapter** **Context Proofread** in paragraph batches with live progress and cancellation over **Studio**'s existing SSE stream (ADR-0006).
- Enforce strict proofreading-only prompts and server-side verbatim span verification so LLMs cannot rewrite prose or inject hallucinated edits.
- Cache results in `studio.db` keyed by `(book_id, chapter_id, paragraph_hash, llm_model)` to avoid redundant token usage and latency.
- Plug findings directly into Spec 046's `SpellIssue` model, **Spell Check** tab (`Context` filter), and TipTap inline popover/decorations.

## Non-Goals

- Whole-**Book** background LLM scanning (reserved for offline Layer 1 in Spec 046).
- Automatic style rewriting, tone adjustments, or summarization.
- Adding LLM credentials or endpoints to **Hosting**.
- Requiring an LLM to be configured for **Studio** or Spec 046 offline **Spell Check** to work.

## Functional Requirements

- **FR-1 (Studio LLM Settings & Connection Check):**
  - Add `SettingLLMURL = "llmUrl"`, `SettingLLMToken = "llmToken"`, and `SettingLLMModel = "llmModel"` to `internal/config/studio/settings.go` with validation matching `ttsUrl`/`ttsToken`/`ttsModel` rules (Constitution V: `llmToken` never logged or returned by any API; `0600` config file).
  - Add `POST /api/studio/llm/check` (on `router`, never in `openRoutes`) to verify connectivity and model availability without exposing `llmToken`.
  - Add an optional **Context Proofread (LLM)** section in **Studio** Settings UI. If unconfigured, Spec 046 continues working normally and the **Context Proofread** button displays a clear link/hint to configure settings.
- **FR-2 (OpenAI-Compatible Client — `internal/proofread`):**
  - Implement a Pure-Go HTTP client sending `POST <llmUrl>/chat/completions` with JSON structured output request.
  - Bearer token is optional (allowing local unauthenticated Ollama/LM Studio servers).
  - Support `context.Context` cancellation and configurable request timeouts.
  - Parse strict JSON array/object responses defensively (handling optional outer code fences if returned by smaller local models).
- **FR-3 (Strict Prompt & Server-Side Guardrails):**
  - System prompt instructs the LLM to report **only** contextual spelling errors, Vietnamese diacritic errors, OCR confusions (`s`/`x`, `ch`/`tr`, `d`/`gi`/`r`, `1`/`l`, `rn`/`m`), and obvious punctuation typos — strictly forbidding style rewrites, synonym swaps, or sentence additions/deletions.
  - Server-side verifier validates every returned item before emitting or caching it:
    - Drops any item whose `original` does not match verbatim in the target paragraph.
    - Drops any item whose replacement is empty (unless obvious duplicate/punctuation) or changes span length beyond safety bounds.
    - Maps verified matches to exact paragraph offsets and sets `source: "llm"` and `kind` (`"spelling" | "confusion" | "ocr" | "punctuation"`).
- **FR-4 (Paragraph Batching, SSE Progress & Cancellation):**
  - Group paragraphs into batches (~2,500 chars per batch) with deterministic paragraph indices.
  - Emit progress, newly discovered issues, completion, and cancellation/error events over **Studio**'s existing SSE stream (`internal/server/studio/events.go`).
  - Record start/completion/failure entries in the **Console** activity log (never logging secrets or full chapter text).
  - Only one active proofread run per **Chapter**; cancelling via `DELETE` stops subsequent batches promptly.
- **FR-5 (`studio.db` Migration v4 — Paragraph-Hash Cache):**
  - Add migration v4 in `internal/studiodb/studiodb.go`:
    - `proofread_cache (book_id TEXT NOT NULL, chapter_id TEXT NOT NULL, paragraph_hash TEXT NOT NULL, llm_model TEXT NOT NULL, issues_json TEXT NOT NULL, created_at TEXT NOT NULL, PRIMARY KEY (book_id, chapter_id, paragraph_hash, llm_model), FOREIGN KEY (book_id, chapter_id) REFERENCES chapters(book_id, id) ON DELETE CASCADE)`
  - Reopening an unchanged **Chapter** returns cached `SpellIssue[]` immediately with zero LLM calls.
  - Re-running **Context Proofread** sends only paragraphs whose `paragraph_hash` is missing for the active `llmModel`, unless `force: true` is requested.
  - Dismissing a suggestion marks it dismissed in the cache so it does not reappear on reload.
- **FR-6 (Studio HTTP API):** Register routes on the **Studio** `router` inside the existing request check and Admin sign-in middleware (never added to `openRoutes`):
  - `POST /api/studio/books/{id}/chapters/{cid}/proofread` — starts/runs proofread (`{force?: boolean}`), streaming progress/results over SSE.
  - `DELETE /api/studio/books/{id}/chapters/{cid}/proofread` — cancels the active proofread run.
  - `GET /api/studio/books/{id}/chapters/{cid}/proofread` — returns cached `SpellIssue[]` matching the **Chapter**'s current paragraph hashes.
  - `POST /api/studio/books/{id}/chapters/{cid}/proofread/dismiss` — marks one cached suggestion as dismissed.
- **FR-7 (Studio UI Integration):**
  - Add a **Context Proofread** action button (plus **Force re-check** option and **Cancel** state while running) in the **Chapter** editor toolbar / **Spell Check** tab.
  - Display live batch progress (`Batch X / Y`).
  - Render `source: "llm"` issues in Spec 046's TipTap decoration plugin (distinct amber/blue underline) and popover showing the LLM's `reason`, suggestion(s), **Accept**, **Dismiss**, and dictionary actions.
  - Surface all findings in Spec 046's **Spell Check** tab under the `Context` filter, reusing **Accept** (in-place TipTap edit preserving **Formatting** and Undo) and **Accept all** (automatic **Version** snapshot).
- **FR-8 (Boundary, Quality & i18n):**
  - **Hosting** remains completely untouched (`TestCommandDependenciesStaySeparated` and `signin_test.go` route walk stay green).
  - External LLM calls are mocked via `httptest.Server` in all unit tests.
  - All user-facing strings use Lingui macros (`en` source, `vi` catalog updated via `pnpm run i18n:extract`); `>= 80%` test coverage on new/modified code; all Go and Web gates green.

## Author Acceptance Checklist (T9)

1. Leave LLM settings blank and confirm Spec 046 offline **Spell Check** works normally, while clicking **Context Proofread** shows a helpful prompt linking to **Studio** Settings.
2. Configure an OpenAI-compatible endpoint (e.g., local Ollama or Gemini OpenAI-compatible URL) and verify **Test connection** succeeds without ever echoing `llmToken` back in the UI or logs.
3. Run **Context Proofread** on a Vietnamese **Chapter** containing contextual errors (`sử lý`, `chuyện`/`truyện`, OCR `1`/`l`); verify live batch progress streams via SSE, amber/blue underlines appear with reasons, and hallucinated edits are never applied.
4. Edit one paragraph and re-run **Context Proofread**; verify only the changed paragraph is sent to the LLM (cached suggestions load immediately for untouched paragraphs). Run **Force re-check** to confirm the cache can be bypassed.
5. Dismiss one suggestion, reload the page, and confirm it stays dismissed; accept multiple suggestions with **Accept all** and confirm an automatic **Version** snapshot is created and **Formatting** is preserved.

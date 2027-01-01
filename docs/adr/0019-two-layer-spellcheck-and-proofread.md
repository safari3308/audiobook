# ADR-0019: Two-Layer Spell Check and Context Proofread in Studio

- **Status:** Accepted
- **Date:** 2027-01-01

## Context

Authors import English and Vietnamese ebooks (often OCR'd or translated) into **Studio** and need both fast whole-**Book** typo scanning and contextual proofreading.

- Pure dictionary and syllable validators catch typos, broken diacritics, and OCR garbage quickly and offline, but cannot catch real-word Vietnamese errors where each syllable is individually valid (such as `sử lý`/`xử lý`, `truyện`/`chuyện`, `sắc xuất`/`xác suất`).
- Browser-native `spellcheck="true"` cannot scan a whole **Book**, lacks per-**Book** custom dictionaries for character and place names, and has weak Vietnamese support.
- External grammar services such as LanguageTool offer limited Vietnamese accuracy beyond Hunspell-level checks.
- **Studio** must remain Pure Go (`CGO_ENABLED=0`, Constitution III), **Hosting** must remain small and decoupled from Studio-only tooling (Constitution II), and automated proofreading must never silently rewrite prose or strip **Formatting**.

## Decision

Adopt a two-layer proofreading architecture in **Studio** sharing one `SpellIssue` data contract and one UI (a **Spell Check** tab in `BottomPanel` plus TipTap ProseMirror decorations):

- **Layer 1 — Offline Spell Check (Spec 046):**
  - Implemented as a Pure-Go package (`internal/spellcheck`), compiled into the **Studio** binary only.
  - Embeds permissive-licensed wordlists (MIT/BSD/CC0/Public Domain): an English wordlist with affix/inflection rules and SymSpell suggestions, plus a deterministic Vietnamese syllable phonotactic validator, a permissive Vietnamese compound wordlist, and a curated JSON table of common confusion pairs (~0.6–1 MB gzipped total; licenses documented in `third-party-notices.txt`).
  - Accepts both old and new Vietnamese tone placement (`hòa`/`hoà`) and `i`/`y` variants (`kĩ`/`kỹ`, `bác sĩ`/`bác sỹ`) by default to minimize noise on imported ebooks.
  - Enables a parallel English wordlist (**Allow English words**) by default for Vietnamese **Books** so embedded terms and names are not flagged.
  - Supports on-demand whole-**Book** scanning (skipping **Leave out** **Chapters** by default) and live debounced checking of the open **Chapter** in TipTap. **Fast View** **Chapters** surface issues in the **Spell Check** tab without mounting TipTap.
- **Layer 2 — Context Proofread (Spec 047):**
  - Optional OpenAI-compatible Chat Completions client (`POST /v1/chat/completions`) configured via Studio settings (`llmUrl`, `llmToken`, `llmModel`), working with local servers (Ollama, LM Studio) and cloud endpoints alike. Secrets follow Constitution V (never logged or returned by any API; `0600` config file).
  - Runs per-**Chapter** in paragraph batches (~2,500 chars/batch) with live progress and cancellation over **Studio**'s existing SSE stream (ADR-0006).
  - Uses a strict prompt limited to contextual spelling, Vietnamese diacritics, OCR confusions (`s`/`x`, `ch`/`tr`, `d`/`gi`/`r`, `1`/`l`, `rn`/`m`), and obvious punctuation typos—forbidding style rewrites or sentence additions/deletions.
  - Applies server-side verbatim span verification, dropping any suggestion whose `original` does not match verbatim in the target paragraph or exceeds length-delta guardrails.
  - Caches results in `studio.db` keyed by `(book_id, chapter_id, paragraph_hash, llm_model)` so unchanged **Chapters** reopen with results intact and re-runs skip cached paragraphs unless forced.
- **Custom Dictionaries (`studio.db`):**
  - **Book Dictionary**: per-**Book** accepted words (character/place names), included in **Backup**/**Restore** v2 and never **Published** to **Hosting**.
  - **Studio Dictionary**: global accepted words shared across all **Books** in one **Studio**.
- **Safe Editing:**
  - Accepting a single suggestion edits TipTap in-place, preserving **Formatting** **Marks** and normal Undo (`Cmd/Ctrl+Z`).
  - **Accept all** creates an automatic **Version** snapshot before applying changes.
- **Boundary:** **Hosting** binary, routes, database, and published **Book** packages remain completely untouched (`TestCommandDependenciesStaySeparated` stays green).

## Consequences

- Whole-**Book** offline scanning works out of the box in under a second with zero external dependencies or API keys.
- Authors who configure an OpenAI-compatible LLM gain high-accuracy contextual Vietnamese and English proofreading inside the exact same UI, without risking lost **Formatting** or silent prose rewrites.
- **Studio** binary size grows by ~1 MB for embedded dictionaries; **Hosting** binary size is unaffected.
- Adding `studio.db` migrations v3 (dictionaries and `allow_english`) and v4 (`proofread_cache`) keeps all proofreading state cleanly inside Studio's SQLite database (ADR-0018).

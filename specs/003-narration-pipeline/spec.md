# Spec 003: Narration Pipeline

Issue: #4. Depends on slice 2 (Book package, chapters, sentences). Studio only.

## Goal

Turn the chapters of a Book into **Parts**: AAC m4a files of about 5-8 minutes, each with per-sentence timing, narrated through `vieneu-tts-service`. The author picks a **Narrator Voice**, listens to a preview, starts narration, sees progress, and can listen to the result.

## Decisions

1. **Transport:** HTTP `POST /v1/audio/speech` with Bearer token (`AUDIOBOOK_TTS_URL`, default `http://127.0.0.1:8000`; `AUDIOBOOK_TTS_TOKEN` from the environment only, never logged or returned by the API). gRPC streaming is a later optimization.
2. **Chunking:** a chunk is whole sentences of the same paragraph, at most 300 characters. A single sentence over 300 characters is split at `;`, `:`, `,`, then at a space, never mid-word. A chunk never crosses a paragraph.
3. **Cache:** each chunk's WAV is stored at `<book>/cache/tts/<sha256>.wav`, keyed by voice, language, speed and text. A repeated run, or a run after editing one paragraph, only synthesizes the missing chunks. `cache/` is never published.
4. **Retry and watchdog:** 3 attempts per chunk with 1 s, 4 s backoff; 503 (engine loading) counts as retryable; 400 does not. Each request has a 180 s timeout. A chapter fails after its chunk fails 3 times; other chapters continue.
5. **Timing:** the service returns one WAV per chunk. Sentence times inside a chunk are estimated in proportion to character counts (punctuation weighted), so a highlight can be off by a fraction of a second; chunk and Part boundaries are exact.
6. **Pauses:** 0.25 s of silence between chunks of one paragraph, 0.6 s after a paragraph, 0.9 s after a heading. Silence counts toward timing and duration.
7. **Parts:** greedy at paragraph boundaries. Close a Part at the first paragraph end where it has at least 300 s; if the next paragraph would push it over 480 s, close at the last chunk boundary at or below 480 s. A Part is never cut inside a chunk, and a chunk is never cut inside a sentence. A chapter shorter than 300 s is one Part. A final Part shorter than 90 s is merged into the previous Part when that stays at or below 540 s.
8. **Encoding:** raw PCM (48 kHz mono s16le) piped to `ffmpeg -c:a aac -b:a 48k -movflags +faststart` (ADR-0003), written to a temp file and renamed. ffmpeg must be on `PATH`; Studio reports "ffmpeg not found" in its status otherwise.
9. **Files per chapter:** `audio/<chapter-id>-PP.m4a`, `timing/<chapter-id>-PP.json`, and `audio/<chapter-id>.json` (the narration record).
   - Narration record: `{voice, language, speed, textHash, createdAt, parts:[{index, file, durationSeconds, firstSentence, lastSentence, size}]}`. `textHash` is the SHA-256 of the chapter's sentence ids.
   - Timing file: `{part, durationSeconds, sentences:[{id, start, end}]}`.
   - A chapter is `stale` when its record's `textHash`, voice or speed differ from the current ones.
10. **Excluded chapters** are skipped. Narrating a chapter removes its previous Part and timing files first (after the new ones are ready).
11. **Jobs:** one narration job at a time per Studio (the engine is single-threaded). State is in memory; the on-disk narration records are the durable result, so a restart loses only the running job, and a re-run resumes from the cache. Cancel stops after the current chunk.
12. **Book fields:** `voice` and `speed` are stored in `book.json` (defaults: first voice matching the language, speed 1.0). Speed range `0.5`-`1.5`.

## API (Studio only)

| Method and path | Purpose |
| :-- | :-- |
| `GET /api/studio/tts` | `{reachable, ffmpeg, voices:[{id,name,gender,description,languages}], error?}` |
| `POST /api/studio/tts/preview` | body `{voice, language, speed}`; returns `audio/wav` of a short fixed sample sentence in that language |
| `PUT /api/studio/books/{id}/voice` | body `{voice, speed}` |
| `GET /api/studio/books/{id}/narration` | `{job, chapters:[{id, state, parts, durationSeconds}]}`; state is `none`, `ready`, `stale`, `running`, `failed` |
| `POST /api/studio/books/{id}/narration` | body `{chapters:[id]}` (empty = all included chapters); 202; 409 if a job is running; 400 without voice/ffmpeg/TTS |
| `DELETE /api/studio/books/{id}/narration` | cancel the running job |
| `GET /api/studio/books/{id}/chapters/{cid}/audio/{part}` | the m4a file (range requests supported) |

`job` is `{bookId, state: running|done|failed|cancelled, chapterId, chunksDone, chunksTotal, error?}`.

## UI

- Book page: Narration section with voice picker (voices that support the book language), speed, preview button, "Narrate all" and per-chapter state with duration and part count, progress bar, cancel.
- Chapter page: one audio player per Part when narrated.
- Messages en/vi. The TTS service unreachable or ffmpeg missing shows a clear banner and disables the buttons.

## Out of scope

Number and abbreviation normalization, publishing, gRPC, multi-voice, parallel jobs, WAV retention option, loudness normalization.

## Acceptance

- Unit tests cover the chunker, Part planner, WAV parsing, cache, retry, record staleness, and the API with a fake TTS server and a fake encoder.
- A real run against the local service produces Parts between 5 and 8 minutes for a long chapter (verified by hand; numbers in the PR).
- `scripts/measure-rtf.sh` reports the real-time factor; the number is in `docs/roadmap.md`.

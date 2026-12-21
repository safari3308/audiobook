# Plan 018

1. `book.Store`: reuse `ChapterContent` (reads one Chapter file); `Manager.Chapters` and `start` parse the manifest once. A counting test proves one manifest parse per call.
2. `narrate.Manager`: `VoiceChanged` on a paused job (`NoteVoiceChange`), `Running`; `SetVoice` handler returns 409 while running.
3. `narrate` cache: per-Chapter folder (`cachePath(dir, chapterID, key)`), flat read fallback, prune on Chapter finish; `book.removeChapterFiles` removes the folder.
4. `narrate/clear.go`: `Storage`, `ClearAudio`, `ClearChapterAudio`, `ClearCache`, all guarded by the manager lock and refusing while a job runs; routes in `studio_narration.go`.
5. Web: `api/narration.ts` (storage, clear calls, `voiceChanged`), `lib/narrationState.ts` (outdated count, job-ended text), `NarrationBadge` pill and taller Chapter rows, `NarrationControls` (outdated banner, save-first, voice-changed text), `StorageControls` (Clear audio / Clear chunk cache with inline `InlineConfirm`), `ChapterAudio` clear button, Preview wording, reload when a job ends, `audio-cleared` feed event.
6. i18n extract and vi strings, roadmap row 17, tasks, real-browser checks with the fake TTS service.

## Decisions

- **Resume after a voice change lives on the server.** A flag on the paused job (set when `SetVoice` really changes voice or speed) cannot desync between tabs or reloads, unlike client state derived from the picker. Rejected: deleting the paused job (the job line could not say the voice changed).
- **Flat cache fallback on read.** Costs one failed open per miss and keeps the user's existing gigabytes useful for the current voice. Rejected: migrating (slow, touches 2,000 files, no gain).
- **One `InlineConfirm` for all three destructive actions**, labelled, Escape-dismissable, focus managed. Not the modal `ConfirmDialog`, which has no Escape or focus handling and would block the panel shortcut.

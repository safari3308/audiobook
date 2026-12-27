# Spec 018: Re-narration

Spec 033 changes one thing here: audio of an earlier voice or speed stays published while its text is unchanged, and clearing audio no longer blocks Publish; it asks before Listeners lose published audio.

Slice 17. Studio only, desktop only. Touches the Go server and the web app. The Book package contract (`book.json`, `chapters/*.json`, `audio/*.json`) does not change, and ADR-0002 stays: the Book package is the source of truth and SQLite is not used for Book metadata.

## Why

Real use of a 2,010-Chapter Book showed three problems:

1. **Slow page load.** `GET /narration`, `publish/readiness` and `export/check` take about 4.6 s. `Manager.Chapters` reads each Chapter through `Store.Chapter`, which re-parses the whole 241 KB `book.json` for every Chapter (2,010 parses, about 87 % of the time).
2. **Voice changes are confusing.** After Pause, a voice change and Resume, only the paused plan is narrated and the job says "Narration finished." although earlier Chapters stay outdated. The "Outdated" badge is cut off in the Chapter list. "Narrate again" is blocked with "Save the voice first". The server accepts a voice change during a running job. The Preview page blames the text when only the voice changed.
3. **No way to start clean.** The chunk cache (`cache/tts/<key>.wav`, key = hash of voice, language, speed and text) is never removed except with the whole Book; a Book that changed voice carries gigabytes of unreachable files, and a paused job leaves chunk files for a Chapter that has no record.

## Behaviour

### A. Faster narration status

`Manager.Chapters` parses the manifest once per call and reads only `chapters/<id>.json` per Chapter. `publish` readiness and Prepare and `export/check` benefit because they call it. Same output as before. Target: at most about 0.7 s on the 2,010-Chapter Book.

### B. Voice change

- **Paused job and a new voice.** Saving a different voice or speed marks the paused job on the server (`voiceChanged`); a marked job has no remaining Chapters, so Resume is not offered, **Narrate all** is the primary button, and the job line says the voice changed. The state lives on the server, so tabs cannot disagree.
- **Chapter list state pill.** The narration state is a coloured pill with short text on its own line, never cut off. Rows are taller (the virtual list's fixed row height moves with them). Text stays, colour is not the only cue. A failure's message is in the pill's tooltip and in Problems.
- **Outdated banner.** After a voice or text change the Narration tab shows "N chapters are outdated" with **Narrate them now** (starts those Chapters, no confirm). When a job ends while included Chapters are still outdated, the job line says how many.
- **Narrate again saves first.** The per-Chapter and "Narrate selected" actions save a changed voice or speed before narrating, like Narrate all. "Save the voice first" and the blocking are gone.
- **No voice change during a job.** `PUT /voice` returns 409 while this Book's job runs (also while it is being paused). The page reloads the Book when a job ends, and shows the 409 with the existing alert.
- **Wording.** The Preview page says "The text or voice changed after this audio was made." The Narrate all tooltip says it narrates new and outdated Chapters.
- **Not in this slice.** Hosting offline copies that keep an old voice (Part URLs carry no version).

### C. Clear audio and chunk cache

- **Cache layout.** New chunks are written to `cache/tts/<chapterId>/<key>.wav`. Existing flat files `cache/tts/<key>.wav` are not migrated; reads fall back to a flat file when the Chapter folder has no such key, so a Book keeps its old speed-ups. Nothing new is written flat.
- **Prune on finish.** When a Chapter finishes narrating, its cache folder keeps only that run's chunk keys.
- **Delete Chapter.** Deleting a Chapter removes its cache folder.
- **Clear audio (Book).** One button in the Narration tab. Deletes every Chapter's record, Parts and timings, and the Book's whole `cache/tts`. Inline confirm: "Delete audio for N chapters and the chunk cache (about X MB)? This cannot be undone and narrating again takes time." with Cancel and a destructive "Clear audio". After it every Chapter is not narrated, the job line is dropped, Publish is blocked until narrated again, and what was already published to Hosting stays until the next publish.
- **Clear audio (Chapter).** A button in the Chapter page's Audio section, shown when the Chapter has audio or leftover chunk files. Removes its record, Parts, timings and cache folder, plus (for a legacy flat cache) the flat keys its text gives under the current voice and speed. Same inline confirm.
- **Clear chunk cache.** A button in the Narration tab showing the cache size ("Chunk cache: 1.7 GB"). Deletes the whole `cache/tts` and keeps narrated audio. Inline confirm.
- **Guards.** Clear audio (Book and Chapter) also return 409 while a publish of the Book runs, because Publish reads Parts from disk while it uploads (clearing the cache is allowed: it is never published). A Chapter cleared during a pause leaves the paused job's finished list, so Resume narrates it again. All three return 409 while a narration job runs; the buttons are disabled with an inline reason while a job runs or is paused (Book-wide Clear audio and Clear chunk cache; the Chapter button while running).
- **Sizes.** Sizes in the confirms come from `GET /narration/storage` (Narration tab) and `GET /chapters/{cid}/narration/storage` (Chapter page, reads only that Chapter's files), never part of the page load.
- **Order of deletion.** The record is removed first, then Parts and timings, so no record points at missing Parts. Only paths inside the Book's own `audio/`, `timing/` and `cache/tts/` are touched; ids from the URL are validated.

### D. New audio replaces the old one in the browser (amended 2026-12-22)

A Chapter's Part keeps its path when it is narrated again, so the browser could play its stored copy of the old audio. `GET .../audio/{part}` answers `Cache-Control: private, no-cache` (range and conditional requests still work). The narration status and the Preview carry `audioVersion`, which changes on every narration, and the Chapter player and the Preview put it in the audio URL as `?v=`. The Preview loads again only when the status reports other audio than the one loaded, so playback keeps its place.

## Out of scope

SQLite for Book metadata (rejected: ADR-0002), migrating the flat cache, Hosting offline copies with an old voice, any Hosting change.

## Acceptance

- GET narration on the 2,010-Chapter Book is at most about 0.7 s; publish readiness and export check drop with it.
- After Pause, voice change: Resume is not offered; Narrate all narrates every non-ready Chapter.
- The state pill is fully readable in the 355 px Chapter list.
- Clear audio, per Chapter and Book-wide, and Clear chunk cache remove exactly the files named above; 409 during a job.
- After Clear audio or Narrate again, the open Chapter page and the Preview play the new audio without a page reload.
- Escape cancels a confirm, focus returns to the button that opened it or to the next sensible control.

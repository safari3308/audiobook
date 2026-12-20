# 010 — Narration controls

Studio could only narrate a whole Book and cancel it. This slice adds pause and resume, per-Chapter narration and replacing a Chapter's audio. Terms: Narration Job, Pause, Resume, Narrate Again (see `GLOSSARY.md`).

## Behaviour

- **Pause** stops the running Narration Job after the current passage (the existing cancel call). Finished passages stay in the chunk cache. The API state stays `cancelled`; the UI calls it paused when chapters remain.
- **Resume** starts a job for the Chapters of the paused job's `plan` that are not in its `finished` list. Passages already in the cache are reused, so nothing is narrated twice. A job is not kept across a Studio restart, so Resume is only offered while the Studio is running.
- **Narrate** (one Chapter, or "Narrate selected" over checkboxes) calls `POST /narration` with the Chapter ids. A Chapter that has no audio or failed reuses finished passages. **Narrate again** (a Chapter that is ready or outdated) sends `replace: true`, which ignores the passage cache and asks the TTS service again for every passage, so the Chapter gets a new take. The old audio is kept until the new audio is complete. A selection that includes a Chapter with audio is sent with `replace: true`.
- **Narrate all** (no ids) narrates only included Chapters that are not `ready` (none, outdated or failed). When every included Chapter is ready the request is refused with a message and the button is disabled.
- Narrating a Chapter is blocked, with the reason shown as text, while the narration status has not loaded, while a start request is in flight, while a job runs, while no voice is saved, and while the picked voice or speed is not saved yet. A selection is cleared only when the start succeeded.
- Resume offers only Chapters that are still included; Narrate all stays available after a voice change (it saves the voice first).
- **Progress** shows `Chapter n of m: title`, the whole-job percentage, and the running Chapter's own percentage in its row.

## API

`POST /narration` accepts `{chapters, replace}`; `replace` needs named chapters. `GET /narration` job gains `plan` and `finished` (Chapter ids), `chapterNumber`, `chapterChunksDone`, `chapterChunksTotal`. No new routes.

## Fixed on the way

A request naming a Chapter also narrated every Chapter after it (the name set emptied while walking the list). Only the named Chapters are narrated now.

## Out of scope

Pausing across a Studio restart, per-Part narration, comparing old and new audio, queueing several jobs.

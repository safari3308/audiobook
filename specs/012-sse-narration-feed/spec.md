# 012 — Live Studio events and the Narration Feed

Studio learns about a **Narration Job** by polling a snapshot every 1.5 s. That shows a progress bar, not the work: the author cannot see which text is being narrated, what is next, or that a stalled job is stalled. This slice adds one Server-Sent Events stream and a **Narration Feed** built on it, per ADR-0006. Narration events only; `publish` and `export` events come with their own slices.

## Behaviour

- `GET /api/studio/events` (Studio only) streams `text/event-stream`. Each event is `id: <seq>`, `event: narration`, `data: <json>`. A comment line `: ping` every 15 s keeps proxies from closing an idle stream.
- **Narration event** fields: `seq`, `at`, `kind`, `bookId`, `chapterId`, `chapterTitle`, `chunk` (1-based), `chunks` (in the chapter), `text` (the chunk's text), `cached` (true when no TTS call was needed), `upcoming` (texts of the next up to 3 chunks), `error`, and `job` (the Job snapshot after the event).
- **Kinds:** `job-started`, `chunk-started`, `chunk-done`, `chapter-failed`, `chapter-done`, `job-ended`, `cleared`.
- **Replay:** a new or reconnecting client receives the feed's stored events first (only those after `Last-Event-ID` when sent), then live ones.
- **Narration Feed** (in memory): the newest 200 events. Cleared by `DELETE /api/studio/narration/feed` (which emits `cleared`), 10 minutes after a job ends, when a new job starts, and on restart. Chunks are the finest step; a failure in a chunk produces `chapter-failed`, and the Job still carries it as today.
- A slow client never blocks narration: events for a client whose buffer is full are dropped for that client, and its next reconnect (or the snapshot) repairs it.
- Hosting has no stream; the route is not registered there or when narration is off.

## Studio UI

- The Narration tab of the inspector shows the Feed: the chunk being narrated now, the next chunks waiting, and recent finished chunks (newest first, failed ones marked), with a "Clear" button. Empty state: "Nothing narrated yet."
- `useNarration` keeps the snapshot fresh from the stream (a reload on each event) and falls back to the old 1.5 s polling only while the stream is disconnected. A stream failure never breaks narration.

## Not in this slice

Per-Sentence timing inside a chunk, publish/export events, a full-screen queue page, persisting the Feed.

## Acceptance

- Starting a job shows `chunk-started` / `chunk-done` events in the Feed within a moment, and the progress bar still advances.
- After 200 events the oldest drop. Clear empties it for every open tab.
- Killing the connection mid-job makes the UI poll until `EventSource` reconnects, and then the Feed refills from replay.
- Go: `-race` clean; ≥80% coverage on the new feed and handler code. Web: ≥80% on touched files.

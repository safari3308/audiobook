# Plan 012

## Backend

- `internal/narrate/feed.go`: `Event`, `Feed` (mutex, ring of 200, `Publish`, `Since(seq)`, `Clear`, `Subscribe` returning a buffered channel and cancel func, `AfterJobEnd` timer via `time.AfterFunc` that is stopped on a new job). Time source injectable for tests.
- `Manager` owns a `*Feed` (`Manager.Feed()`). `start` resets the feed and publishes `job-started`; `narrateChapter` publishes `chunk-started`, `chunk-done` (with `cached`) and `chapter-failed`; `run` publishes `chapter-done` and `job-ended` and arms the 10-minute clear. Every event carries a copy of the Job.
- `internal/server/studio_events.go`: `GET /api/studio/events` (SSE with `Flusher`, replay, ping, ends on request context) and `DELETE /api/studio/narration/feed`. Registered with the other narration routes.

## Frontend

- `api/narration.ts`: `NarrationEvent` type, `clearFeed()`.
- `hooks/useStudioEvents.ts`: opens one `EventSource`, collects events (cap 200), reports `connected`. 
- `hooks/useNarration.ts`: reload on events; poll only when not connected.
- `components/NarrationFeed.tsx` (presentational) in the Narration tab; Lingui strings; vi catalog.

## Risks

- `http.TimeoutHandler` or a gzip middleware would buffer the stream; check `server.go` middleware order.
- Dropped events for slow clients: acceptable by design.

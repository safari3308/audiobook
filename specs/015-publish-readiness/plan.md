# Plan 015

1. `internal/publish/readiness.go`: `CheckReadiness(books, narration, id)` shares the ready test with `Prepare` (one helper `chapterReady`), so the two cannot drift.
2. `internal/server/studio_publish.go`: `GET .../publish/readiness`, registered with the other publish routes; needs `publish.Manager` (nil: not registered).
3. `web/src/api/publish.ts` `readiness`; `usePublishReadiness` hook (reloads with the status); `PublishPanel` shows the count, the not-ready list with links, the last published time, and disables Publish when not ready.
4. i18n, vi strings, roadmap row 14, tasks.

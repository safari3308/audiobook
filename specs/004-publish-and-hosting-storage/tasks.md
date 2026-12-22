# Tasks: Publish API and Hosting Storage

- [x] `internal/library`: path and manifest validation, size limits, Store with plan, put (staged, hash-checked), commit (atomic swap, rollback), delete, startup recovery.
- [x] Hosting routes `/api/publish/v1/*` with constant-time bearer auth; off when no token is configured.
- [x] Config: `AUDIOBOOK_PUBLISH_URL` (https, or http for loopback, no credentials in the URL) and `AUDIOBOOK_PUBLISH_TOKEN`.
- [x] `internal/publish`: package builder (included and narrated chapters only), client with retries, job manager (one at a time, cancel), `publish.json` state.
- [x] Studio routes for status, publish, cancel and unpublish.
- [x] UI: Publish panel on the Book page (progress, replace confirmation, unpublish confirmation), en/vi.
- [x] Tests: library, hosting HTTP, end-to-end publish/republish/conflict/unpublish/cancel, mode separation, web.
- [x] README, roadmap.
- [x] Long Books: measured limits, 413, hash-named staging, new plan when upload URLs expire, end-to-end test with 8,711 files on both storages.

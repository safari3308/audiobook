# Tasks 041

Gates for each PR: `AGENTS.md`, "Verification" (Go `gofmt`/`vet`/`test -race`/`build`; frontend `lint`/`test`/`build` + `.gitkeep` restore on PR 2). Update `HANDOFF.md` with each tick. ADR: `docs/adr/0017-sse-for-hosting-admin.md`.

## PR 1: Hosting Admin SSE Backend (`feat/hosting-admin-sse-backend`)

- [x] T1 Create reusable SSE transport helper `internal/server/web/sse.go` (headers, `retry:`, `event:`/`data:`, `: ping`, `Flush`) with unit tests (FR-2)
- [x] T2 Implement `AdminEvents` hub and `GET /api/admin/events` in `internal/server/hosting/admin_events.go`: `adminGuard` + `sessionEnd` context expiry/sign-out, non-blocking subscriber buffer (32), concurrent stream cap (32, `429`), `retry: 1000`, 15 s ping; wire into `server.go` and `cmd/audiobook-hosting/main.go` (FR-1, FR-3) (after T1)
- [x] T3 Add emission hooks for all 5 hybrid events: `moves` (inline, immediate on state change, ~250 ms throttle during `copying`), `freeing` (inline), `studios` (invalidation), `storages` (invalidation + startup state transitions), `books` (invalidation) (FR-4, FR-9) (after T2)
- [x] T4 Go tests (`>= 80%` on new/modified code), gates (`gofmt -l .`, `go vet ./...`, `go test -race ./...`, `CGO_ENABLED=0 go build ./...`), PR, blind review, fixes, merge (FR-10)

## PR 2: Hosting Admin SSE Frontend (`feat/hosting-admin-sse-web`, after PR 1)

- [ ] T5 Implement `web/src/lib/adminEvents.ts` shared native `EventSource('/api/admin/events')` store gated by subscriber mount + `visibilityState !== 'hidden'`, with reconnect/visible resync signaling (FR-5, FR-6, FR-8)
- [ ] T6 Wire `adminEvents` into `AdminShell`, `useAudioMoves`, `useStudios`, and `useAdminLibrary`: consume inline `moves`/`freeing`, refetch on `books`/`storages`/`studios`, pause polls while connected, keep 1 s Pairing Code tick, fall back to polling when disconnected, resync on reconnect/visible (FR-7, FR-8, FR-9) (after T5)
- [ ] T7 Vitest tests (`>= 80%` on new/modified code), browser smoke test (1 stream, closes on hidden/leave, fallback polling when blocked), gates, PR, blind review, fixes, merge (FR-10)

## Acceptance

- [ ] T8 **The author** walks through the 5-item acceptance list in `spec.md`

# Plan 041: Hosting Admin SSE

Split into **2 independent PRs**: Backend first (PR 1), Frontend second (PR 2). Zero new Go or npm dependencies.

## Key Design Decisions

1. **Shared SSE transport helper (`internal/server/web/sse.go`):**
   - Small helper setting `Content-Type`, `Cache-Control`, `X-Accel-Buffering`, writing `retry:` / `event:` / `data:` / `: ping`, and flushing.
   - Keeps `internal/server/hosting` clean and lets a future Listener SSE stream reuse the framing logic without exposing Admin events.
2. **Event hub owned by `internal/server/hosting` (`AdminEvents`):**
   - `AdminEvents` holds subscribers behind a `sync.Mutex`, enforces `maxAdminStreams = 32` (returning `429` when full), and broadcasts via non-blocking sends to buffered channels (cap `32`, closing slow clients so they reconnect cleanly).
   - Wired through `hosting.Deps.Events` (optional; if nil in tests/legacy wiring, handlers fall back safely to no-op).
   - Session lifetime: `adminGuard` passes session expiry metadata (`sessionEnd`: `left`, `over`, `signOut`) in request context so `GET /api/admin/events` exits immediately on sign-out or session expiry (mirroring Studio's `sessionEndKey`).
3. **Hybrid emission hooks (no S3 calls inside SSE loop):**
   - **`moves` (inline, throttled ~250 ms for `copying`):** `audiomove.Queue` accepts an optional `OnChange(func([]Move))` callback fired on queue/state transitions (immediate) and during active `copying` progress (throttled ~250 ms).
   - **`freeing` (inline):** Emit `freeing` snapshot when `admin_library` unpublishes, when `moves` completes, and when background Storage freeing reports changes (via an optional notifier hook or lightweight watcher only when `>= 1` Admin subscriber is connected and freeing bytes are non-zero).
   - **`studios` (invalidation):** Emit `{}` after `POST /api/admin/pairing-code`, `POST /api/publish/pair`, and `DELETE /api/admin/studios/{sid}`.
   - **`storages` (invalidation):** Emit `{}` after `POST/PUT/DELETE /api/admin/storages` and when `storagesettings.Manager` transitions startup state (`starting` → `ready`/`locked`/`unreachable`).
   - **`books` (invalidation):** Emit `{}` after successful Studio publish and Admin/Studio unpublish.
4. **Battery-friendly frontend (`web/src/lib/adminEvents.ts`):**
   - One shared native `EventSource('/api/admin/events')` managed by subscriber refcount, gated by `AdminShell` mount and `useVisible()`.
   - Exposes `connected`, `resyncTick` (incremented on reconnect after disconnect or returning to `visible`), latest inline `moves` / `freeing`, and per-topic invalidation counters/callbacks for `books`, `storages`, `studios`.
   - `useAudioMoves`, `useStudios`, and `useAdminLibrary` disable their polling `setTimeout`/`setInterval` when `connected` is true and resume them automatically when disconnected.

## File Map

### PR 1 — Backend (`feat/hosting-admin-sse-backend`)
- `internal/server/web/sse.go` (+ `sse_test.go`) — reusable SSE headers, frame writer, ping helper.
- `internal/server/hosting/admin_events.go` (+ `admin_events_test.go`) — `AdminEvents` hub (cap 32, buffer 32, non-blocking drop), `GET /api/admin/events` handler, session-end handling.
- `internal/server/hosting/pairing.go` — pass optional `sessionEnd` context in `adminGuard`; emit `studios` on code create, redeem, and studio revoke.
- `internal/server/hosting/admin_library.go` & `publish.go` — emit `books` (and `freeing` when applicable) on publish/unpublish.
- `internal/server/hosting/admin_storages.go` — emit `storages` on add/update/remove.
- `internal/server/hosting/server.go` — add `Events *AdminEvents` to `Deps` and register `GET /api/admin/events`.
- `internal/audiomove/queue.go` — optional `SetOnChange` hook with immediate state-transition emit and 250 ms throttle for `copying` progress.
- `internal/storagesettings/manager.go` — optional `SetOnStateChange` callback for lifecycle transitions.
- `cmd/audiobook-hosting/main.go` — construct `hosting.NewAdminEvents()` and wire callbacks.

### PR 2 — Frontend (`feat/hosting-admin-sse-web`, after PR 1)
- `web/src/lib/adminEvents.ts` (+ `adminEvents.test.tsx`) — shared native `EventSource` store with visibility pause/resume, reconnect tracking, inline event state, and topic listeners.
- `web/src/components/AdminShell.tsx` — mount the `AdminEvents` subscription while inside `/admin/*` and `visible`.
- `web/src/hooks/useAudioMoves.ts` — consume inline `moves`, pause 3 s poll while connected, fallback poll when disconnected, resync on reconnect/visible.
- `web/src/hooks/useStudios.ts` — listen for `studios` invalidation, pause 3 s poll while connected (keep 1 s countdown tick), fallback poll when disconnected, resync on reconnect/visible.
- `web/src/hooks/useAdminLibrary.ts` — consume inline `freeing` + `books`/`storages` invalidations, pause 15 s freeing poll while connected, fallback poll when disconnected, resync on reconnect/visible.
- Update/add unit tests and run browser smoke test verifying 1 SSE connection, pause on hidden/leave, live updates, and fallback polling.

## Verification Gates

- Go: `gofmt -l .`, `go vet ./... && go test -race ./... && CGO_ENABLED=0 go build ./...` (`>= 80%` on new/modified packages).
- Frontend (PR 2): `(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep` (`>= 80%` on new/modified files).

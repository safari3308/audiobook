# ADR-0017: Hosting Admin Pushes Live Events Over One SSE Stream

- **Status:** Accepted (amends ADR-0006's statement that Hosting has no need for SSE)
- **Date:** 2026-12-31

## Context

When ADR-0006 was written, Hosting served static Books to Listeners and had no long-running Admin jobs. Hosting Admin now manages:

- **Audio Moves** (`audiomove.Queue`), which copy Book audio between Storages over minutes or hours (polled every 3 s).
- **Pairing Codes** (`pairing.Codes`), which expire after 5 minutes or transition when a Studio pairs (polled every 3 s).
- **Background Storage cleanup** (`freeingBytes`), which deletes unreferenced objects after unpublish or Move Audio (polled every 15 s).
- **Published Books and Storage lifecycle state** (`starting` → `ready` / `locked` / `unreachable`), which previously required a manual refresh.

Polling wastes requests when nothing changes and delays status updates when something does. Only the browser needs live updates; it never sends commands back over this stream.

## Decision

1. **One Admin-only SSE endpoint:** Hosting serves `GET /api/admin/events` using plain `net/http` and `http.Flusher` with zero new dependencies. A small reusable SSE frame/ping helper lives in `internal/server/web/sse.go` so a future Listener stream (`GET /api/hosting/events` for maintenance notices or new Book updates) can reuse the transport without mixing Admin data.
2. **Native `EventSource`:** Hosting browser auth uses `HttpOnly`, `SameSite=Lax` signed session cookies rather than JS-accessible Bearer tokens. Native `EventSource('/api/admin/events')` automatically sends the session cookie and `Sec-Fetch-Site: same-origin` (satisfying `RequireSameOrigin`), handles `retry:` reconnection, and avoids reimplementing SSE parsing in JavaScript.
3. **Hybrid payloads:**
   - High-frequency, cheap-to-read state (`moves` from memory/SQLite and `freeing` from memory) is pushed inline. Active `copying` move progress is throttled to ~250 ms; state transitions (`queued` / `copying` / `stopped` / `done` / `cancelled`) are pushed immediately.
   - `books`, `storages`, and `studios` emit lightweight invalidation events (`{}`), prompting the client to refetch the authoritative REST endpoints. This keeps slow S3 checks out of the SSE broadcast path and preserves one source of truth.
4. **Session-bounded and backpressure-safe:**
   - Protected by `adminGuard` (Admin role + same-origin, or loopback `AUDIOBOOK_DEV_NO_AUTH`).
   - Sets `Content-Type: text/event-stream`, `Cache-Control: no-store`, `X-Accel-Buffering: no`, `retry: 1000`, and sends `: ping` every 15 s.
   - Closes immediately on request cancel, Admin sign-out (`svc.Ended`), or session expiry (`svc.Left <= 0`).
   - Each subscriber gets a non-blocking buffered channel (cap 32). Slow or stalled subscribers are closed rather than blocking workers or other tabs; they reconnect and resync via REST.
   - Concurrent Admin SSE connections are capped at 32 (`429 Too Many Requests` beyond cap).
5. **Battery-friendly client lifecycle (no Service Worker):**
   - The frontend opens one shared `EventSource` only while mounted inside `AdminShell` **and** `document.visibilityState !== 'hidden'`.
   - Navigating away from `/admin/*` or hiding the tab / locking the screen immediately closes the stream (0 background connections, at most 1 active stream per device in normal browsing).
   - Returning to `visible` or reconnecting after an error reopens the stream and performs a one-shot REST resync.
6. **Automatic polling fallback:** When SSE is connected, the existing polling intervals in `useAudioMoves` (3 s), `useStudios` (3 s; the local 1 s countdown tick stays), and `useAdminLibrary` (15 s freeing poll) pause. When SSE is disconnected or blocked by a proxy, those existing polling timers automatically resume as fallback.

## Alternatives Rejected

- **Custom `fetch`-based SSE:** Needed only when JS must attach an `Authorization: Bearer` header. Hosting browser auth uses `HttpOnly` cookies (and `DevNoAuth` rejects `Authorization` headers), so a custom parser adds risk and maintenance for zero benefit.
- **Service Worker / `SharedWorker` connection sharing:** Service Workers are killed by browsers after ~30 s and can drain mobile battery; `SharedWorker` is unsupported on Android Chrome and iOS Safari.
- **Keep polling only:** Unnecessary idle load and delayed UX feedback for Move Audio and Pairing Code transitions.
- **Full inline payloads for all topics:** Running S3 `Stats`/list calls inside the SSE loop would couple every subscriber to the slowest Storage and duplicate REST logic.

## Consequences

- Admin UI updates immediately when moves, pairing codes, freeing bytes, Storages, or Books change, with zero idle polling when SSE is up.
- Reverse proxies in front of Hosting must not buffer `GET /api/admin/events` (`X-Accel-Buffering: no` is set; proxies that still block SSE transparently degrade to polling).
- Listener routes remain REST-only in spec 041; `internal/server/web/sse.go` prepares the ground if a Listener announcement stream is added later.

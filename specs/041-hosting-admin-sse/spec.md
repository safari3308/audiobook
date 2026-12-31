# Spec 041: Hosting Admin SSE

Issue: none. ADR: [docs/adr/0017-sse-for-hosting-admin.md](../../docs/adr/0017-sse-for-hosting-admin.md) (amends ADR-0006). Builds on specs 027, 037, 039 and 040.

## Goal

Replace idle polling on Hosting's Admin pages with one Admin-only Server-Sent Events stream (`GET /api/admin/events`) using native `EventSource` and hybrid payloads, while keeping automatic polling fallback when disconnected and zero background battery drain when tabs are hidden.

## Requirements

### Backend (`audiobook-hosting`)

- **FR-1 (`GET /api/admin/events`)** Register an Admin-only SSE endpoint protected by `adminGuard` (Admin role + same-origin check, or loopback `AUDIOBOOK_DEV_NO_AUTH`). Respond with `Content-Type: text/event-stream`, `Cache-Control: no-store`, `X-Accel-Buffering: no`, initial `retry: 1000`, and `: ping` comments every 15 s. Close the stream promptly when `r.Context().Done()` fires, the Admin signs out (`svc.Ended(sess.ID)`), or the session expires (`svc.Left(sess) <= 0`).
- **FR-2 (Reusable SSE helper)** Extract a small shared helper (`internal/server/web/sse.go`) for SSE headers, frame writing (`event:`/`data:`), and ping comments so future Listener SSE (`GET /api/hosting/events`) can reuse it without coupling to Admin data.
- **FR-3 (Event hub & backpressure)** Implement an in-memory Admin event hub (`internal/server/hosting/admin_events.go`):
  - Per-subscriber non-blocking buffered channel (cap `32`). If a slow or stalled subscriber overflows its buffer, drop/close that subscriber without blocking workers or other tabs.
  - Cap concurrent Admin SSE connections at `32`; requests beyond the cap receive `429 Too Many Requests`.
- **FR-4 (Event types & hybrid payloads)** Emit 5 typed events:
  - `moves` (inline): `{"moves":[...]}` emitted immediately on queue/state transitions (`queued`, `copying`, `stopped`, `done`, `cancelled`) and throttled to ~250 ms during active `copying` progress ticks.
  - `freeing` (inline): `{"freeing":{...}}` emitted when background Storage cleanup (`freeingBytes`) changes or finishes.
  - `studios` (invalidation): `{}` emitted when a Pairing Code is created, redeemed, or a Studio is revoked.
  - `storages` (invalidation): `{}` emitted when a Storage is added, updated, removed, or changes startup lifecycle state (`starting` → `ready`/`locked`/`unreachable`).
  - `books` (invalidation): `{}` emitted when a Book is published (by a Studio) or unpublished (by an Admin or Studio).

### Frontend (`web/`)

- **FR-5 (Shared `EventSource` client)** Provide `web/src/lib/adminEvents.ts` using native `EventSource('/api/admin/events')` (cookie auth, no custom `fetch` SSE, no Service Worker).
- **FR-6 (Lifecycle & battery preservation)** Open the shared `EventSource` only while mounted inside `AdminShell` **and** `document.visibilityState !== 'hidden'`. Close it immediately when navigating away from `/admin/*` or when the tab becomes `hidden`; reopen when returning to `visible`.
- **FR-7 (SSE-first with polling fallback)**
  - When SSE is `connected`, pause polling timers in `useAudioMoves` (3 s), `useStudios` (3 s; keep the local 1 s countdown tick), and `useAdminLibrary` (15 s freeing poll).
  - When SSE is unavailable (`typeof EventSource === 'undefined'`) or disconnected, automatically run the existing polling timers as fallback.
- **FR-8 (Reconnect & visibility resync)** On SSE reconnect (`open` after a disconnect) or when the tab returns to `visible`, trigger a one-shot REST resync of `moves`, `studios`, and `books`/`storages` so no event missed while offline is lost.
- **FR-9 (REST stays authoritative)** All existing `/api/admin/*` REST endpoints keep their current shapes and remain the source of truth for initial loads, mutations, and fallback polling.

### Verification

- **FR-10** No new dependencies. `>= 80%` coverage on new/modified Go and TypeScript code; `TestCommandDependenciesStaySeparated` stays green.

## Not in this spec

Listener SSE (`GET /api/hosting/events`, tracked in `docs/roadmap.md` under Later); Studio SSE changes; `BroadcastChannel` / `navigator.locks` leader election across side-by-side desktop windows; Service Worker background connections.

## Acceptance

1. With Hosting running and an Admin signed in, opening `/admin/*` opens exactly one `GET /api/admin/events` request and pauses the 3 s / 3 s / 15 s polling timers while connected.
2. Starting, progressing, stopping, or cancelling an Audio Move updates `/admin/moves` and the sidebar active-move badge in real time without polling.
3. Creating a Pairing Code and redeeming it from a Studio updates `/admin/studios` immediately without waiting for a poll tick; publishing or unpublishing a Book updates `/admin/books`; adding/updating/removing a Storage or finishing background `freeing` updates `/admin/storages`.
4. Hiding the browser tab (or navigating back to `/library`) closes the `EventSource` immediately; returning to the tab opens a fresh stream and resyncs state via REST.
5. Blocking or failing `/api/admin/events` (e.g., proxy abort / offline) transparently falls back to the existing polling intervals and recovers once the stream reconnects.

# ADR-0006: Studio Pushes Live Events Over One SSE Stream

- **Status:** Accepted; the scope of the feed is widened by ADR-0008; Hosting Admin SSE added by ADR-0017
- **Date:** 2026-12-21

## Context

A **Narration Job** can run for hours. Studio learned its state by polling a snapshot (`chunksDone`, `chunksTotal`, current **Chapter**), which cannot show which **Sentences** are waiting, being narrated or failed. The author wants to see the work line up to know it is running. Export and Publish are also long and silent. Only the browser needs updates; it never sends anything back on this channel. Hosting never generates audio and has no need for it.

## Decision

Studio serves one Server-Sent Events stream, `GET /api/studio/events`, built with plain `net/http` and `Flusher`, with no new dependency. Events are typed (`narration` first; `publish` and `export` later) so adding one changes neither the endpoint nor the client hook. The existing snapshot endpoint stays: it gives the first load and the state after a reconnect, and the browser's `EventSource` reconnects by itself. The polling loop in `useNarration` is removed once the stream works.

The **Narration Feed** is in memory only: the newest 200 events, cleared by the author at any time, 10 minutes after a **Narration Job** ends, when a new job starts and on restart. Its finest step is a chunk (whole **Sentences** of one paragraph, at most 300 characters), because a chunk is one TTS call. Failures stay in the Job as today.

Changed by ADR-0008 and spec 022: the feed is now part of the **Console**, keeps its entries after a **Narration Job** ends and across jobs, and is cleared only by the author and by a restart. The stream starts every connection with the whole list (`snapshot`, which names the run of Studio) and then sends each new `entry`. A tab replaces its list with the snapshot, so neither a lost connection, a restart nor a Clear that it missed can leave an entry missing or twice.

Alternatives rejected: keep polling (no per-Sentence view, wasteful at a short interval); WebSocket (two-way channel and more code for a one-way need).

## Consequences

- The Studio chapter and narration views update the moment a chunk finishes.
- Studio-only: Hosting does not open the stream.
- One long-lived connection per open Studio tab; a proxy in front of Studio must not buffer it.
- The feed is not a log: restarts lose it by design, matching **Narration Job** not surviving a restart.

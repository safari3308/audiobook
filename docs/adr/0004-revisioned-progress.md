# ADR-0004: Listener Progress Is Revisioned, Not Last-Write-Wins

- **Status:** Accepted
- **Date:** 2026-12-20

## Context

A **Listener** uses several devices, sometimes offline, and often falls asleep with audio running. A device that was outdated could send an old position and overwrite a newer one. Device clocks are not trustworthy.

## Decision

Hosting keeps one **Progress** record per **Listener** and **Book** with a server-side revision counter. Every save carries the revision the device last saw. A matching revision is accepted and increments the counter; a stale revision gets `409` with the current **Progress** and the device that wrote it, and nothing is saved. The player pauses and asks to jump to the newer place or keep the local one; only "keep" overwrites, with the fresh revision. There is nothing to choose, so nothing is asked, when the newer record was written by the saving device itself while it still remembers a revision of the **Book** (not after a sign-out), or holds the places the **Listener** was just shown and chose (spec 034). Offline devices queue only the latest position and replay it under the same rule. **Progress** stores Part id, offset and sentence id, plus both the **Stopped Place** and the **Last Interaction Place** for the bedtime resume banner. Only what the **Listener** does (play, pause, seek, choosing a Chapter or a place, closing the session) is an interaction; audio that goes on to the next **Chapter** by itself moves the **Stopped Place** alone (spec 034). After a republish, the sentence id maps the place into the new timing file, clamping to the nearest sentence by index if it is gone.

## Consequences

- A stale or long-offline device cannot silently overwrite newer **Progress**.
- Players must handle the 409 prompt; the save loop is every 15 seconds and on pause, seek and chapter change.
- Deliberate backward seeks stay valid (no forward-only rule).

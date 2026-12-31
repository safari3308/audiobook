# ADR-0002: A Book Is a Folder Package; SQLite Holds State Only

- **Status:** Accepted
- **Date:** 2026-12-20

## Context

Books are created in Studio and copied to Hosting. They are large (hundreds of MB of audio) and must be portable and inspectable.

## Decision

A **Book** is a folder: `book.json` (manifest: metadata, chapters, parts, hashes), `chapters/<chapter-id>.json` (paragraphs and sentences with stable sentence ids; named by id so merging and splitting never renumber files, order lives in the manifest), `audio/<chapter-id>-PP.m4a`, `timing/<chapter-id>-PP.json`, `audio/<chapter-id>.json` (the narration record: voice, speed, text hash and Part list), `cover.jpg`. `cache/` holds synthesized chunks for reuse and is never published. Publish copies the folder as-is, skipping files whose hash Hosting already has. SQLite stores only app state: Listener **Progress**, Studio job queue, publish state.

## Consequences

- Backup, restore and rsync of a Book need no database export.
- Hosting can rebuild its library by scanning the data directory.
- Sentence ids are stable hashes so **Progress** survives republishing (see ADR-0004).
- Since spec 025 the published `book.json` may carry `contributors` and `credits`, shown to Listeners as plain text. Hosting decodes strictly and checks their limits again, so it is updated before Studio.
- A Chapter may be marked as the **Introduction** (`kind: "introduction"`, `edited` once written by hand), and the Narrator Voice's display name is kept (`voiceName`) so its text does not depend on the TTS service. These stay in the Studio's package and are not published.
- Since spec 020 the Studio also keeps `history/<chapter-id>/` (the 10 newest Versions of a Chapter's title and text) and `undo-split/` (what is needed to take the latest split at the cursor back). Publish and Export never read them.
- Amended 2026-12-31 by ADR-0018 (spec 043): **Studio** now keeps its working copy of Book metadata, Chapter text, Versions, undo snapshots, narration records and timings in `studio.db` (SQLite), leaving only binary media (`cover.*`, `audio/*.m4a`, `cache/tts/`) on the filesystem. Published **Books** on **Hosting** remain unchanged.

# Roadmap

Each slice is one issue, one spec (`specs/<NNN>-*/`), one PR. Hosting slices 4 and 5 can run with auth disabled on localhost until slice 6.

| # | Slice | Issue |
| :-- | :-- | :-- |
| 1 | Skeleton: repo shell, modes, config, CI, embedded UI, i18n (done) | #2 |
| 2 | Studio: import EPUB/TXT/MD, chapter editor, metadata, normalization (done) | #3 |
| 3 | Studio: narration pipeline, Parts, AAC encoding, timing, voice picker. Measure the real-time factor first (done; see spec 003) | #4 |
| 4 | Publish API and Hosting storage (done; see spec 004) | #5 |
| 4b | Pluggable Storage: filesystem or S3-compatible (Oracle Always Free), migrate command (done; see spec 005 and ADR-0005) | #16 |
| 5 | Hosting reader and player PWA (speed 0.75-2.5x in 0.05 steps, Media Session, offline per Chapter) (done; see spec 006) | #6 |
| 6a | Zitadel OIDC sign-in, roles with email fallback (done; see spec 007) | #7 |
| 6b | Per-Listener revisioned Progress, Sleep Timer, Unattended Cap, resume banner (done; see spec 007) | #7 |
| 7 | PDF import (done; see spec 008) | #8 |
| 8 | Dictionary lookup: Hosting proxy with cache over Wiktionary and dictionaryapi.dev (done; see spec 009) | #9 |
| 9 | Narration controls: pause and resume, narrate one Chapter, narrate again (see spec 010) | - |
| 10 | Studio desktop layout (Stitch designs in `docs/design/studio`), windowed Chapter list (done; see spec 011) | - |
| 11 | Studio SSE stream and Narration Feed (ADR-0006; done, see spec 012) | - |
| 12 | Studio Preview (read-only, reuses reader components; done, see spec 013) | - |
| 13 | EPUB Export with generated navigation, Contributors and Credits, stale-audio warning (ADR-0007; done, see spec 014) | - |
| 14 | Publish readiness: see which included Chapters are not narrated before publishing (done, see spec 015) | - |
| 15 | Studio workspace tabs: flat Tabs component, Chapter and Preview editor tabs, Inspector restyle, remembered layout (done, design `studio/ide-workspace`; see spec 016) | - |
| 16 | Studio bottom panel: Narration feed and controls, Problems, shortcuts, status bar (done, design `studio/ide-workspace`; see spec 017) | - |
| 17 | Re-narration: faster narration status, voice-change fixes, Clear audio and chunk cache (done, see spec 018) | - |
| 18 | Studio workspace layout: two columns, Book action bar, drawer, one-line Chapter list, docked player (done, design `studio/workspace`; see spec 019) | - |
| 18b | Chapter check after import: find joined Chapters, review and split them, opening pages (done, see spec 024) | - |
| 18c | Introduction from the Book details, Credits on Hosting, front pages at import, Delete Chapter (done, see spec 025) | - |
| 19 | Chapter editor like a book page (Tiptap), autosave, last 10 Versions, slash commands (done; see spec 020) | - |
| 20 | Rich text: bold, italic, quote, scene break, line break, from import to Hosting and Export (spec 023, built) | - |
| 21 | Reflow paragraphs: break long text at sentence ends, with preview and undo (done, see spec 021) | - |
| 22 | Console: all Studio activity in one place (ADR-0008; done, see spec 022) | - |
| 23 | First-run setup: questions in the terminal, settings and Books in `~/.audiobook`, `make install` (done, see spec 026) | - |
| 24 | Pair a Studio with Hosting: Admin page, 5-minute code, token per Studio (ADR-0010; done, see spec 027) | - |
| 25 | Studio refuses requests from other sites, public names and proxies (done, see spec 028) | - |
| 26 | Studio from another computer behind OIDC sign-in (ADR-0011; done, see spec 029; a real tunnel and identity provider not yet tried) | - |
| 27 | `audiobook backup` and `audiobook restore`, a lock on the data folder (done, see spec 030; Windows not yet run) | - |
| 28 | Two TTS APIs, documented for others, and a repository ready to be public (ADR-0012; done, see spec 031; public since 2026-12-24) | - |
| 29 | Player bar on every Hosting page, audio that goes on between pages (done, see spec 032) | - |
| 30 | Publish a Book in steps, and Chapters without audio (done, see spec 033) | - |
| 31 | Continue listening, and the Listener's place on the Book page (done, see spec 034) | - |
| 32 | Menu for selected text instead of a tap, and Bookmarks (spec 035: built; the acceptance list not yet tried on real phones) | - |
| 33 | Voice ids of Vocadock, without narrating again (spec 036: built; not yet tried against a running Vocadock) | - |
| 34 | Several Storages: audio in a Storage of its own, Unpublish on Hosting, Move Audio (ADR-0014; done, see spec 037) | - |
| 35 | Studio and Hosting as two binaries of one repository (ADR-0016; done, see spec 038) | - |
| 36 | Storages set up on the Admin page, encrypted secrets, folders beside S3, one driver API (ADR-0015; spec 039: built; acceptance T16 pending) | - |
| 37 | Admin area laid out for wide screens that folds down to a phone, Profile Avatar menu, 3-item BottomNav, and virtualized Book tables (spec 040: built; acceptance T11 pending) | - |
| 38 | Hosting Admin SSE: live updates for Audio Moves, Pairing Code, Storage cleanup, Books and Storages (spec 041: built; acceptance T8 pending; see ADR-0017) | - |
| 39 | Studio large-chapter Fast View: virtualized viewer with regex search and split before mounting Tiptap (spec 042: built; acceptance T6 pending) | - |
| 40 | Split Book and Series: split a Book into new Books by Chapter range, Series metadata and order in Studio and Hosting (planned; see spec 044) | - |
| 41 | Markdown round-trip: copy Chapter as Markdown, preview diff and apply proofread Markdown back with automatic Version snapshot (spec 045: built; acceptance T8 pending) | - |
| 42 | Studio offline EN/VI Spell Check: Pure-Go checker, Book and Studio Dictionaries, whole-Book scan, Spell Check bottom tab and inline TipTap highlights (planned; see spec 046 and ADR-0019) | - |
| 43 | Studio Context Proofread: optional OpenAI-compatible LLM per-Chapter proofread with SSE progress, paragraph-hash cache and strict span guardrails (planned; see spec 047 and ADR-0019) | - |

## Later, not planned yet

- [The phone reads English Books itself](ideas/on-device-speech.md): speech made in the browser for Books published without audio. Needs a trial on a real phone first.
- Hosting Listener SSE (`GET /api/hosting/events`): optional read-only stream reusing `internal/server/web/sse.go` for server maintenance notices and new Book updates.

## Not in v1

OCR for scanned PDFs, MOBI/AZW, multi-voice or dialogue, per-sentence language switching, full-text search, highlights and notes, inline images, self-registration, sharing between Listeners, podcast RSS, native apps.

## Open facts

- The real-time factor of the TTS Service is unmeasured; it decides narration time per book.
- Vietnamese definitions come from English Wiktionary and are written in English; a Vietnamese-to-Vietnamese source (Kaikki dumps, offline) is a later option.

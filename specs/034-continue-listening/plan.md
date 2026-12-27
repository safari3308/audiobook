# Plan 034: Continue Listening, and Where the Listener Is

Only Hosting changes. One route gets more fields; no database change.

## Shape

- **Hosting** (`internal/library`, `internal/server/hosting_progress.go`): a pure function in `library` finds a Part and offset in a manifest. `GET /api/progress` adds an optional `book` to each record:

  ```json
  "book": {
    "durationSeconds": 72000, "chapterCount": 80,
    "stopped":     { "chapterTitle": "...", "chapterNumber": 12, "chapterSeconds": 200, "bookSeconds": 10800, "chapterDurationSeconds": 900 },
    "interaction": { "chapterTitle": "...", "chapterNumber": 12, "chapterSeconds": 180, "bookSeconds": 10780, "chapterDurationSeconds": 900 }
  }
  ```

  A place whose Chapter is gone is left out; `book` is absent when the Book is not published. `progress` does not import `library`; the handler joins them. Both stores answer `Get` from memory.
- **`web/src/lib/place.ts`** (pure): where a Place is in a manifest (same fields as above), which place counts (spec A1), and which button that gives (B1). The Book page feeds it from the manifest, the Reading tab from the route, so the rules exist once.
- **`web/src/lib/progress.ts`**: `audiobook.place.<bookId>` holds the last known places. Written on every save, whatever its outcome, on every answer of the server, and when the other device's place is accepted. Its prefix joins `LOCAL_PREFIXES`.
- **`web/src/lib/listeningSession.ts`**: `Arrival` says when the session moved on by itself. `useSessionRunner` then saves only the Stopped Place.
- **`web/src/hooks/useBookPlace.ts`**: session, queued place, server and device in the order of A4, with the 3 second limit. Loads again when the session of the Book ends, after its save has settled.
- **`web/src/hooks/useContinue.ts`**: what a tap does, for the button and the Reading tab. It makes the shared element ready inside the tap, then navigates with the `Arrival` state that exists today, or without it when the banner has to ask.
- **Components** (presentational): `ListenButton`, `PlaceLine`, the mark in the Chapter list.

## Two pull requests

1. **Keep the right place.** Rule A2, what the device remembers (A3), the banner offline, the question about another device (A5), and the new fields of the route. The Listener sees better offers, and no new screen.
2. **Show it and continue.** The Book page, the Chapter list and the Reading tab.

## Decisions

- **10 minutes of audio decides between playing and asking.** While audio plays, only the Stopped Place is saved, so closing the app always leaves the two apart. Asking on every difference would ask nearly every time.
- **The server sends positions, not a verdict.** Which place counts is decided in one function in the web app, also offline. Rejected: the same rule in Go and in TypeScript.
- **Rejected: loading manifests in the Reading tab,** and copying title and share into each Progress record, which goes stale after a republish.
- **An automatic move is marked where it starts** (end of the Chapter), not guessed from whether audio was playing: a tap on "next" also happens during playback.
- **ADR-0004 stays valid.** It gets one sentence on what counts as an interaction; `GLOSSARY.md` says the same.

## Risks

- **iOS:** the tap happens on a page without a player, and the audio loads on the next one. Checked on a real iPhone, also with the app just opened.
- **Opening the session's own Chapter ignores the arrival** (`openListening`). The button must use the session's actions there, also for "Listen again" in a Book with one Chapter.
- **The session reports its position several times a second.** Only the line with the place may be redrawn, not a list of 2,000 Chapters.
- **An older app that is still open** saves automatic moves as interactions until it is reloaded. Harmless: that is today's behaviour.
- **`content-visibility`** makes heights in a long list estimates. "Go to current Chapter" is checked with 2,000 Chapters.

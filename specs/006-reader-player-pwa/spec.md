# Spec 006: Hosting Reader and Player PWA

Issue: #6. Builds on specs 004 and 005. Sign-in comes in slice 6 (issue #7).

Spec 033 adds Chapters without audio: how they are read, how playback passes them, and downloads of text.

## Goal

A Listener opens Hosting on a phone, sees the Library, opens a Book, reads the text with the current Sentence highlighted while the audio plays, taps a Sentence to jump there, changes speed, locks the screen and keeps listening, and downloads a Chapter for offline use. The app is installable.

## Access (until sign-in exists)

Listener routes live under `/api/library` and answer `401 {"error":"sign-in is not set up yet"}` unless `AUDIOBOOK_DEV_NO_AUTH=true`. That flag is accepted only for Hosting bound to a loopback address; Load fails otherwise. Publish-receive routes keep their own bearer token and are unaffected. The UI shows a clear "sign-in is not set up yet" screen on a 401.

## API (Hosting)

| Route | Answer |
| :-- | :-- |
| `GET /api/library` | `[{id,title,author,language,cover?,durationSeconds,publishedAt,chapterCount}]`, newest first |
| `GET /api/library/books/{id}` | the published manifest (chapters, Parts, durations) |
| `GET /api/library/books/{id}/files/{path}` | one published file; `path` must be listed for the Book. fs: served from disk with Range support. s3: 302 to a short-lived presigned URL |

## UI

- **Library** (home): grid of covers with title, author, duration; empty and error states; sign-in-not-ready state.
- **Book**: cover, title, author, chapter list with duration and a download control per Chapter, play button.
- **Reader and player** (one screen, full height): Chapter text in paragraphs, current Sentence highlighted and scrolled into view (unless the Listener scrolled away), tap a Sentence to seek (replaced by spec 035: a tap does nothing; select text and choose "Listen from here"). Bottom player: a slim bar with play/pause, back 15 s, forward 30 s and the time left, and a sheet with previous and next Chapter, scrubber, elapsed and remaining time, speed (0.75 to 2.5 in 0.05 steps, kept across Books) and Sleep Timer (spec 032). Part changes are seamless (the next Part starts on its own). The audio goes on while the Listener visits other pages.
- **Reader settings** (Settings tab): text size (4 steps) and line spacing, kept on the device.
- **Media Session**: title, author, cover; play, pause, seek back and forward, previous and next track; position state, so lock screen and headset controls work.
- **Downloads tab**: Chapters stored on the device with size, play and remove; total size.

## Playback in WebKit (Safari, and every browser on iOS)

- WebKit plays no audio it cannot name: every published audio file is served or wrapped as `audio/mp4`, and other files with their own type. A presigned URL asks for the type (`response-content-type`), uploads are signed with it, and audio from the offline copy is retyped, so older copies need no new download.
- When the element refuses a network URL, the player fetches the Part into a typed Blob and goes on at the same place, once per load. Only when a missing type was the reason (media error 4 before any metadata, and Storage answered with no audio type) are later Parts fetched this way, until the page is reloaded.
- While a Part is fetched nothing plays; Play, "Listen from here" (which replaced the Sentence tap, spec 035) and skip apply to the Part on its way. After a failure any of them loads the Part again at the Listener's place.
- One audio element serves the whole listening session, because iOS lets an element start by itself only after a tap has started it. Studio's players use their own.
- Before an element's first play, iOS never finishes a seek made on a source that has no data yet. The player keeps a chosen place to itself until `loadeddata` and gives it to the element then. A start that waits for it is muted until the seek ends; whatever else ends the wait unmutes it.
- A refused start leaves the player paused and ready; it is not an error. A real error shows one line with the technical reason and never a URL.

## Offline

- A Chapter download stores its Parts audio, timing files and chapter text in the Cache API (`audiobook-offline-v1`), keyed by the Hosting file URL without any query string, plus the Book manifest and cover. Storage uses the same URL the app fetches, so the player and reader read the cache first and fall back to the network.
- Audio from the cache is played from a blob URL, so no service worker is needed for Range requests.
- The service worker precaches the app shell and serves it offline (navigations fall back to the cached `index.html`); it never caches `/api/` responses.
- Downloads can be removed. A failed or interrupted download leaves nothing half stored (the Chapter is marked downloaded only when every file is in the cache). Persistent storage is requested.

## Out of scope

Progress and resume across devices, Sleep Timer, Unattended Cap (slice 6); dictionary lookup; search; PDF.

## Acceptance

- Go: library routes closed without the flag, open with it, Range works, redirects for object storage, flag refused off loopback, routes absent in Studio.
- Web: unit tests for the player hook (speed range and step, Part advance, seek by sentence, active sentence lookup), offline module (download, partial failure cleanup, remove), Media Session wiring, and the pages' states. At least 80% statement coverage.

## Operational notes

- With the S3 backend the file route answers 302 to a presigned URL on the bucket. Playing it needs no CORS (the second try of a refused URL does), but downloading a Chapter for offline use reads it with `fetch`, so the bucket must allow `GET` from the site origin (the spike already checks that `Access-Control-Allow-Origin` is returned).
- While `AUDIOBOOK_DEV_NO_AUTH=true`, the Library routes also refuse any `Host` that is not `localhost`, `127.0.0.1` or `[::1]` (DNS rebinding guard).
- The downloads index lives in localStorage and the files in the Cache API. If the browser evicts one and not the other, remove and download the Chapter again.

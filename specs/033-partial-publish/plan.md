# Plan 033: Publish a Book in Steps, and Chapters Without Audio

Hosting first, then Studio, in three pull requests. No database change. The formats are in ADR-0013.

## Shape

### Hosting

- **`internal/library`:** `ChapterRef.NoAudio` (`noAudio`, omitted when empty). `ValidateManifest` accepts a Chapter with Parts and no `noAudio`, or without Parts and with `later` or `never` and a duration of 0; at least one Chapter needs Parts. Such a Chapter has one file.
- **`GET /api/progress`:** `book` also gets `audioLater` (some Chapter has `later`; it hides the share), `audioEndsForNow` (such a Chapter follows the last one with audio; it decides "The audio ends here for now") and `lastAudioChapterNumber`, so the Reading tab applies the same rules as the Book page without a manifest. A Chapter with audio follows a place when the place's Chapter number is lower than the latter, so no field per place is needed. To go on from the end of a Chapter, the Reading tab asks the Book page, which has the manifest.
- **`web/src/lib/audioChapters.ts`** (new, pure): first, last, next and previous Chapter with audio, and what follows when a Chapter ends (`play`, `later` or `end`). Everything that uses `chapters[index + 1]` or `chapters[0]` for playback today goes through it: `useSessionRunner`, `useContinue`, the lock screen.
- **`web/src/lib/place.ts`:** `listenAction` takes the last Chapter with audio instead of the number of Chapters. The share is absent while audio is missing.
- **A page to read:** `ListenPage` shows a Chapter without Parts with its own component. It loads the text with `useChapterContent` and never calls `openListening`, so a running session, its place and the player bar are untouched. Selection menu, lookup and Bookmarks are shared with the listening page, not copied.
- **A reader from before this spec** plays on into a Chapter without audio, stays silent there and saves its start as the Stopped Place (seen with the build before PR 1). It cannot be changed, so `PUT /api/progress` leaves out a place with no Sentence and offset 0 in a Chapter that is published without audio. A place made while the Chapter had audio has one of the two.
- **`web/src/lib/offline.ts`:** an entry of the index gets `textOnly: true` when no audio was stored; entries without it have audio. When the Chapter has Parts now, the button offers the audio and the download replaces the text as well. Until then the text of such an entry is read from the network first, because the new times belong to the new text.

### Studio

- **`internal/book`:** `ChapterMeta.TextOnly`. One function sets the choice (`narrate`, `text`, `leaveOut`) for one or many Chapters; both PATCH routes take `choice` instead of `excluded`. Split, Bulk Split and its undo carry the choice. Code that asks "is it narrated" keeps reading `Excluded`.
- **`internal/publish`:** the outline takes every Chapter that is not Leave out. Whether a Chapter has audio to publish is decided from its record and its text, not from the narration state, which mixes text, voice and failures:

  | Chapter | Published as |
  | :-- | :-- |
  | Text only | `never`, also when it still has audio |
  | record matches the text, any voice or speed | with audio |
  | being narrated right now | `later`, because its files are being replaced |
  | no record, or the text changed | `later` |

- **Confirmation:** `publish.json` also keeps the ids of the Chapters published with audio (`audio`). A Narrate Chapter that goes out as `later` would lose audio when it is in that list; for a `publish.json` without the list, when it has a record; without `publish.json`, or with one whose `target` is not the Hosting in use, never, because this Studio published nothing there. A record does not count beside a list: it would name a Chapter again after its confirmed publish, while the status says "published". Readiness returns the count, the first 200 names with the reason, and a key made from the whole list. `POST publish` takes that key as `asText`; without it, or when the list has changed since, the answer is 409 and nothing is sent.
- **Audio that only Hosting knows about:** another Studio, an old `publish.json` or a Hosting switched away and back make the list say too little. Before it uploads, the job reads the published Book (`GET /books/{id}`, which every Hosting has). When that is not what this Studio published last, or `publish.json` has no list, the waiting Chapters that have Parts there and were not in the list above are asked about too: the job ends in state `conflict` with their list, and `POST publish` takes its key as `hostedAsText`.
- **Replace:** when Hosting holds the Book and `target` and `publishedAt` equal those in `publish.json`, the job goes on as an overwrite. Otherwise it asks, as today.
- **A Chapter's files belong together:** the record is removed before a narration touches a Part and written anew afterwards. The job therefore compares, after hashing, each published record and the hash of its Chapter file with what the package was chosen from, and Hosting refuses a file that changes later because its hash differs. Either way the job fails with `changed` and "publish again"; nothing is committed. A Chapter that goes out as text is one file and may be narrated meanwhile.
- **Limits:** Readiness gives the files of this publish and the forecast with all audio (at least three files per waiting Chapter). Only the first can block; the second warns.
- **Older Hosting:** `outdatedHosting` also recognises a manifest with `noAudio`, and its message no longer speaks only of Contributors and Credits.

## Three pull requests

1. **Hosting plays and shows Books with Chapters without audio** (`feat/chapters-without-audio`). Tested with hand-made manifests; nothing changes for the Books that exist.
2. **Studio: the choice per Chapter** (`feat/chapter-choice`). Text only Chapters are published; a Book still needs audio for all Narrate Chapters.
3. **Studio: publish in steps** (`feat/publish-in-steps`). Waiting Chapters, audio of an earlier voice, the confirmation, no needless "replace".

Hosting is deployed after PR 1 and before a Studio with PR 2 is used.

## Decisions

- **Text only keeps `excluded: true`.** Narration, Problems and the counts then need no change, and an older Studio errs on the safe side.
- **Rejected: a snapshot of the files** (hard links) so that a publish never has to be repeated. It adds a folder to clean up after a crash and needs a file system with hard links.
- **A key instead of a yes for the confirmation.** The author confirms the Chapters that were shown, not whatever the list has become.
- **A Chapter being narrated goes out as text.** Publishing while a long Narration Job runs is the main use of this spec, so the job must not block it. If that Chapter had audio before, it is named, with the reason, and the author can wait.
- **Rejected: a verdict per Book from Hosting** about what would be lost. It needs a new route, and an older Hosting would not have it. The published manifest is enough.

## Risks

- **A Chapter without Parts reaches code that assumes one:** `parts[0]?.index ?? 1`, durations of 0, an empty audio source. PR 1 looks at every use of `parts` in `web/src`.
- **An open or installed older reader** gets a Chapter without Parts. It may show an idle player, but must not crash or save a place there. Checked with the build before PR 1.
- **"Continue listening" at the end of a Chapter** would start that Chapter again. Within the last second it goes on with the next Chapter with audio, also when the session is long gone.
- **iOS:** passing over Chapters must keep the shared audio element, or the audio stops on a locked phone. Checked on a real iPhone.
- **`publish.json` of a Book with thousands of Chapters** grows by about 15 bytes per Chapter. A Backup may hold it; an older Studio ignores the new field.
- **A long upload while a Narration Job narrates published Chapters again** (a new voice) can fail with "publish again" more than once. Pausing the job avoids it.
- **Status calls `Prepare`** and compares digests; a Book that only waits for audio must say "published", not "changed", until something new can be sent.

# Tasks 033

Gates for every PR, in the repository root:
`(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep`, then `gofmt -l .`, `go vet ./... && go test -race ./... && CGO_ENABLED=0 go build ./...`. Coverage of new and changed code is at least 80%.

## PR 1: Hosting (`feat/chapters-without-audio`)

- [x] T1 `noAudio` in the manifest and its validation, on both Storages; tests: Parts and `noAudio` together, neither, unknown value, no Chapter with audio, a manifest from before this spec
- [x] T2 `lib/audioChapters.ts`; tests: Text only between two Chapters, audio later, both in a row, first and last Chapter, no audio at all
- [x] T3 Playback goes on, stops and says why (spec 9); previous and next, also on the lock screen (after T2)
- [x] T4 Page to read without a session (spec 8, 10); tests: audio of another Chapter goes on, nothing is saved, Bookmarks and lookup work, "Listen from here" is absent
- [x] T5 Place, button and share on the Book page (spec 11), a test per row of the table; a saved place in a Chapter that lost its audio opens its text at the Sentence (after T2, T4)
- [x] T6 The new fields of `GET /api/progress`, and the Reading tab from them, also offline from what the device keeps (after T5)
- [x] T7 Chapter list: "Text only", "Audio later", and how much audio the Book has so far (spec 7)
- [x] T8 Downloads of text, and "Audio available" (spec 12); tests: an old index entry, text changed since the download, offline with a newer manifest but without the audio
- [x] T9 Every other use of `parts` in `web/src` checked; Vietnamese strings; specs 004, 006 and 034 point here
- [x] T10 Browser check at 320 px and wide, by keyboard, with 2,000 Chapters of which 10 have audio; the older reader build against such a Book
- [x] T11 Gates, PR, blind reviews, fixes, merge
- [ ] T12 The author deploys Hosting and listens past a Text only Chapter on a locked iPhone and Android phone

## PR 2: the choice (`feat/chapter-choice`, after PR 1)

- [x] T13 `TextOnly` in the Book folder and one function for the choice; tests: a Book from before, `textOnly` without `excluded`, Split, Bulk Split and undo, Backup and Restore
- [x] T14 Both PATCH routes and the typed client take `choice` (after T13)
- [x] T15 Chapter list, menus, selection bar, filter, Chapter page and Problems with the three choices, one or many Chapters (after T14)
- [x] T16 Check of front pages: Leave out, or Text only for a page with real text (after T14)
- [x] T17 Publish sends Text only Chapters; Readiness and its limits count them; the message for an older Hosting (after T13)
- [x] T18 Preview shows Text only Chapters as Hosting does; Export contains them, and its option covers Leave out (after T13)
- [x] T19 Vietnamese strings; specs 014, 015 and 025 point here
- [ ] T20 Gates, PR, blind reviews, fixes, merge

## PR 3: publish in steps (`feat/publish-in-steps`, after PR 2)

- [ ] T21 What a Chapter is published as, a test per row of the table in the plan; one Chapter of the text with audio is needed, the Introduction alone is not enough
- [ ] T22 `publish.json` with the Chapters that had audio; the list of those that would lose it, and its key (after T21); tests: corrected text, Clear Audio, being narrated, changed list, more than 200, a `publish.json` from before
- [ ] T23 No "replace" for what this Studio published last; tests: another Studio published since, unpublished, another target
- [ ] T24 Limits now and with all audio (after T21)
- [ ] T25 Publish tab: how much audio goes out, the notice about an earlier voice, the Chapters to confirm; the Book action bar and status agree with it (after T21 to T24)
- [ ] T26 A second publish sends only new files, against a real Hosting on both Storages; a saved place is unchanged
- [ ] T27 Preview marks "Audio later"; Vietnamese strings; specs 004, 015 and 018, the README and the roadmap say what was built
- [ ] T28 Browser check with 2,000 Chapters, by keyboard, and publishing while a Narration Job runs
- [ ] T29 Gates, PR, blind reviews, fixes, merge
- [ ] T30 The author tries the acceptance list with a real Book

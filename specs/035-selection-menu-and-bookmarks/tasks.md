# Tasks 035

Gates for every PR, in the repository root:
`(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep`, then `gofmt -l .`, `go vet ./... && go test -race ./... && CGO_ENABLED=0 go build ./...`. Coverage of new and changed code is at least 80%.

## Trial

- [x] T1 The trial page of the plan, outside the repository
- [x] T2 The author tries it on an iPhone and an Android phone (after T1). Chrome on Android and screen readers are still untried. "Stop" on an iPhone with selected lines under it was seen only in the iOS simulator
- [x] T3 The answers are in `plan.md`; the author decides between selecting and the fallback (after T2): selecting. **Nothing below starts before this.**

## PR 1: the menu (`feat/selection-menu`)

- [x] T4 `lib/textSelection.ts`; tests: inside a Sentence, across Sentences and paragraphs, backwards, bold and line breaks, code points outside the BMP, only spaces, over 200
- [x] T5 `lib/lookupWord.ts`; tests: the cases of spec 009, FR-2, English and Vietnamese
- [x] T6 `useTextSelection` and `SelectionMenu` (after T4); tests: selection lost before the click, selection outside the text, same selection again
- [x] T6a Touch rule on the bottom stack and on Preview's player (after T6); tests: one click per tap, none after a finger that slides off, sliders untouched, nothing changed without a selection
- [x] T7 `Reader` without tap and word buttons, one Tab stop, Left, Right, Enter, Escape (after T6); test: a selection and an audio position redraw only the Sentences concerned
- [x] T8 Listening page: Look up and "Listen from here"; "Look up words" is gone; following waits and comes back only if it was on (after T5, T7)
- [x] T9 Studio's Preview: the same menu with "Listen from here", none without audio (after T7)
- [x] T10 Vietnamese strings; specs 006, 009 and 013 say what replaced the tap
- [x] T11 Browser check at 320 px and wide, by keyboard, with a very long Chapter; iOS simulator: every control of the player bar, with selected lines under it
- [ ] T11a On the user's phones: the app itself on iPhone and in Chrome on Android; VoiceOver and TalkBack: "Sentences as buttons", then a Sentence, opens the menu
- [x] T12 Gates, PR, blind review, fixes, merge

## PR 2: Bookmarks (`feat/bookmarks`, after PR 1)

- [x] T13 `internal/bookmark`; tests: same twice, earlier time kept, remove what is gone, 500 per Book, two Listeners
- [x] T14 Routes (after T13); tests: another Listener's Bookmarks, signed out, content type, unknown field, body and change limits, same Bookmark in both lists; no words in the log
- [x] T15 `lib/bookmarks.ts` and `useBookmarks`; tests: offline add, add then remove, failed send, answer after sign-out, another Listener, same selection from two devices
- [x] T16 Where a Bookmark opens after a republish: id, nearest same words, position, Chapter gone (pure function with tests)
- [x] T17 `Arrival.show`; tests: no save, no seek, the banner still offers, the running Chapter only scrolls
- [x] T18 Menu entry and sign in the text (after T15)
- [x] T19 `BookmarkList` on both pages, with Undo (after T15, T16, T17)
- [x] T20 `deploy/DEPLOY.md` says that the backup holds Bookmarks; Vietnamese strings; roadmap and spec say what was built
- [x] T21 Browser check at 320 px and wide, by keyboard, offline and online again; iOS simulator: menu, list and sign, with selected lines under the buttons. Seen there: the page scrolls a handle out from under the menu, which can hide the navigation, so the buttons move down just as one taps. Left as it is
- [x] T22 Gates, PR, blind review, fixes, merge
- [ ] T23 The author tries the acceptance list on an iPhone and an Android phone, also the buttons with a long selection under them

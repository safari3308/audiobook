# Tasks 034

Gates for every PR, in the repository root:
`(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep`, then `gofmt -l .`, `go vet ./... && go test -race ./... && CGO_ENABLED=0 go build ./...`. Coverage of new and changed code is at least 80%.

## PR 1: keep the right place (`feat/keep-listening-place`)

- [x] T1 Moving on by itself saves only the Stopped Place (A2); tests: end of a Chapter on the listening page and on another page, "next" during playback, "next" on the lock screen
- [x] T2 The device remembers the last known places (A3); tests: saved, queued, conflict, accepted, answer of the server, sign-out, another Listener
- [x] T3 `lib/place.ts`: where a Place is in a manifest, and which place counts (A1), with a test per row of the table and at exactly 10 minutes
- [x] T4 The resume banner offline (after T2); the question about another device with one or two places (A5, after T3)
- [x] T5 `GET /api/progress` with `book`; tests: clamped offset, Chapter gone, Book not published, only the Listener's own records
- [x] T6 ADR-0004, `GLOSSARY.md` and spec 007 say what counts as an interaction; Vietnamese strings
- [x] T7 Gates, PR, blind review, fixes, merge

## PR 2: show it and continue (`feat/continue-listening`, after PR 1)

- [x] T8 `useBookPlace` with the order of A4 and the 3 second limit; tests: slow server, late answer, session ends while the page is open
- [x] T9 `useContinue`: play from the place, ask, start, listen again, running session, one-Chapter Book (after T8)
- [x] T10 Book page: button and place line; a test per row of the table in B1; nothing is saved by looking (after T9)
- [x] T11 Chapter list: mark and "Go to current Chapter"; a new position does not redraw the list (after T8)
- [x] T12 Reading tab from the new fields, and from what the device remembers when offline; the places in the answer of the Progress list are remembered on the device (A3), without raising the revision (after T9)
- [x] T13 Vietnamese strings; roadmap and this spec say what was built
- [x] T14 Browser check at 320 px and wide, by keyboard, with 2,000 Chapters
- [x] T15 Gates, PR, blind review, fixes, merge
- [x] T16 The author tries the acceptance list on an iPhone and an Android phone: used by the author, no problem reported

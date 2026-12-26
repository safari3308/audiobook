# Tasks 032

Gates for every PR, in the repository root:
`(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep`, then `gofmt -l .`, `go vet ./... && go test -race ./... && CGO_ENABLED=0 go build ./...`. Coverage of new and changed code is at least 80%.

## PR 1: the session moves to the shell

- [ ] T1 Session store with selectors; tests that a position update does not redraw other readers
- [ ] T2 Session runner in `HostingShell`: player, Progress, timers, Media Session, end of Chapter (after T1)
- [ ] T3 `ListenPage` uses the session; the session still ends when the page is left; existing page tests pass with unchanged expectations (after T2)
- [ ] T4 The place is saved when a session ends or is replaced; tests for leaving, another Chapter and sign-out (after T2)
- [ ] T5 Gates, PR, blind review, fixes, merge

## PR 2: bar, sheet, other pages, navigation (after PR 1)

- [ ] T6 `PlayerBar` in both forms, with messages; tests
- [ ] T7 `PlayerSheet` with today's controls: focus, Escape, tap outside, stays open across Chapters; tests
- [ ] T8 Bottom stack: banner, question, "Jump to current", dictionary, end-of-page space, safe area (after T6)
- [ ] T9 The session goes along to other pages, ✕, return to the Chapter, moving on without navigation (after T6)
- [ ] T10 Hide and show the navigation: pure function with a test per row of the table in spec C, hook, reduced motion (after T8)
- [ ] T11 Vietnamese strings; `GLOSSARY.md` checked against the UI
- [ ] T12 Specs 006 and 034, roadmap and `docs/design/DESIGN.md` say what was built
- [ ] T13 Browser check at 320 px and wide, with large text and keyboard; Studio Preview unchanged
- [ ] T14 Gates, PR, blind review, fixes, merge
- [ ] T15 The author tries the acceptance list on an iPhone and an Android phone

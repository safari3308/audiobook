# Tasks 038

One branch and pull request: `refactor/two-binaries`. Gates for each task: `AGENTS.md`, "Verification". Update `HANDOFF.md` with each tick.

- [x] T1 Split `internal/server` into `web`, `studio` and `hosting`: moves first, then `Deps` and `New` per side; one binary still
- [x] T2 `internal/config` split into shared, `studio` and `hosting`; old mode settings (FR-3) (after T1)
- [x] T3 `cmd/audiobook-hosting`; commands of the other side (FR-1, FR-4) (after T2)
- [x] T4 Dependency test for both commands (FR-2) (after T3)
- [x] T5 Makefile, Dockerfile with the link, CI (FR-5 to FR-7) (after T3); build the image and start it with an environment as in `deploy/.env.example`
- [x] T6 README, AGENTS.md, `deploy/`, constitution, help texts (FR-9) (after T3)
- [ ] T7 Gates, PR, blind review, fixes, merge
- [ ] T8 **The author** updates a Studio and a Hosting (acceptance 1 and 2)

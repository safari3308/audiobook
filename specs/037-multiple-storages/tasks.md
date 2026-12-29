# Tasks 037

Gates for every PR, in the repository root: `gofmt -l .` prints nothing, `go vet ./... && go test -race ./... && CGO_ENABLED=0 go build ./...`, and when `web/` changed `(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep`. Coverage of new and changed code is at least 80%.

After every task: tick it here and update `HANDOFF.md` in the same commit, then push, so that another agent can go on from the branch alone.

## PR 1: can RustFS do it (`feat/s3spike-any-endpoint`)

- [x] T1 `s3spike`: `-endpoint` and the new checks of the plan; tests against a local fake server (FR-23)
- [x] T2 `deploy/rustfs/` compose file and the DEPLOY.md section (FR-24)
- [x] T3 Gates, PR, blind review, fixes, merge
- [x] T4 **The author** installs RustFS on the NAS and runs the spike from outside the home network. **Stop here if a check fails.**

- [x] T4a `s3spike`: `-quick` leaves out the listing over 1,000 keys; the cleanup has no fixed 10 minutes and says how far it is (on the branch of PR 2)

## PR 2: Hosting with several Storages (`feat/audio-storages`, after T4)

- [x] T5 Configuration (FR-1 to FR-3); tests: today's `.env`, each missing value, same bucket twice, `fs` with others, no key in any error
- [x] T6 `bucket` split out of `S3Store` without a change of behaviour; the existing tests pass unchanged
- [x] T7 `audioStorage` in the record, Library ids, plan, commit, get and locate over two buckets (FR-4, FR-7, FR-9 to FR-11, FR-21) (after T5, T6); tests: unreachable at startup, at plan and at commit; a record from before; a foreign id
- [x] T8 Limits (FR-8) (after T7); tests: exactly full, two plans at once, blobs that are already there
- [x] T9 Cleanup per bucket (FR-20) (after T7); tests: a delete that takes 20 seconds blocks no commit, a plan that needs a blob being deleted, a delete that timed out, empty Main Storage with a full Audio Storage, one bucket unreachable, the same blob in both
- [x] T10 Publish routes: storages, optional `audioStorage`, codes (after T8)
- [x] T11 `storage migrate` refuses (FR-22); `.env.example` and DEPLOY.md
- [x] T12 Gates, PR, blind reviews, fixes, merge

## PR 3: choosing and hearing (`feat/choose-audio-storage`, after PR 2)

- [x] T13 Studio client and job: storages, `audioStorage`, messages for full and unreachable (FR-5, FR-6, FR-11); tests against an older Hosting
- [x] T14 Publish tab: the choice and the reasons (after T13)
- [x] T15 Player message (FR-12); tests: off, 503, offline device, other failures unchanged, trying again
- [x] T16 Vietnamese strings; browser check of both; gates, PR, blind reviews, fixes, merge

## PR 4: Unpublish on Hosting, space freed at once (`feat/admin-unpublish`, after PR 2)

- [x] T17 `removed/<id>.json` and its cleanup (FR-10, FR-26); tests: files an hour old, a file another Book uses, published again at once, Audio Storage off, restart between the two writes
- [x] T18 Admin routes: Storages and Books, unpublish (FR-25) (after T17); tests: Basic Listener and signed-out are refused
- [x] T19 Admin page: Storages, Books, the question (FR-13, FR-25) (after T18); 320 px and wide, by keyboard
- [x] T20 Studio: a Book unpublished on Hosting, the choice of a Storage again, the question (FR-27, FR-28) (after PR 3)
- [x] T21 Vietnamese strings; gates, PR, blind reviews, fixes, merge

## PR 5: Move Audio (`feat/move-audio`, after PR 4)

- [x] T22 Copy, check and switch of one Book, with `retired` (FR-15, FR-16); tests: a file missing or changed at the destination, record changed meanwhile, moving back within 24 hours, restart before `until`
- [x] T23 Queue in `app.db`: order, retries, stop, Continue, Cancel, restart (FR-14, FR-17, FR-18) (after T22)
- [x] T24 Locks between move, publish and unpublish (FR-19) (after T23); tests with the race detector
- [x] T25 Admin routes and page: choose Books, progress, space to be freed (FR-13, FR-14) (after T24); 320 px and wide, by keyboard; Vietnamese strings
- [ ] T26 Gates, PR, blind reviews, fixes, merge
- [ ] T27 **The author** deploys and goes through the acceptance list with a real Book

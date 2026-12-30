# Tasks 039

Gates for each task: `AGENTS.md`, "Verification". Update `HANDOFF.md` with each tick. Starts after spec 038: everything here belongs to `cmd/audiobook-hosting` and Hosting's packages.

## PR 1: Driver API (`feat/storage-drivers`)

- [x] T1 `internal/storage`: API, errors, fields of a kind; `drivertest` (FR-21)
- [x] T2 S3 driver out of `s3_minio.go`, passing `drivertest` against a local HTTP server (after T1)
- [x] T3 Folder driver: atomic checked writes, MD5 kept, free space, confinement (FR-16, FR-18) (after T1; independent of T2)
- [x] T4 `docs/storage-drivers.md` (FR-22); gates, PR, blind review, fixes, merge

## PR 2: Library on drivers (`feat/library-on-drivers`, after PR 1)

- [x] T5 Library, cleanup and Move Audio on the driver API; S3 behaves as before (FR-19)
- [x] T6 Uploads and downloads through Hosting for a driver without signed URLs (FR-17, FR-23) (after T5)
- [x] T7 Change of layout for `fs`, stopped at every step in tests (FR-20) (after T5)
- [x] T8 Check with a real Studio and a local RustFS: publish, play, move between folder and S3; gates, PR, blind review, fixes, merge

## PR 3: Settings (`feat/storage-settings`, after PR 2)

- [x] T9 `internal/secretbox` and the master key (FR-8, FR-11)
- [x] T10 Table, validation, check of a Storage, add, change and remove while running (FR-1 to FR-7, FR-10) (after T9)
- [x] T11 Start without a Storage, with one that is off or locked, taking over a Library (FR-12 to FR-14) (after T10)
- [x] T12 Import from the environment (FR-15); DEPLOY.md, `.env.example`, the storage and secrets lines of `AGENTS.md`; gates, PR, blind review, fixes, merge

## PR 4: Admin screen (`feat/storage-admin`, after PR 3)

- [ ] T13 Routes and guard tests
- [ ] T14 List, form, check, remove, first set-up; 320 px and wide, by keyboard; Vietnamese strings (after T13)
- [ ] T15 Gates, PR, blind review with a look at security, fixes, merge
- [ ] T16 **The author** goes through the acceptance list

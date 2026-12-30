# Handoff 037

Updated after every task, in the same commit as its tick in `tasks.md`. At most 10 lines below this one.

- **Read:** `AGENTS.md`, `spec.md`, `plan.md`, `tasks.md`, ADR-0014.
- **Branch / PR:** none open. PR #95 to #100 are merged; the code of this spec is complete.
- **Done:** T1 to T27 (`ErrAudioMoving`, 409 `audio_moving`) (`MoveAudio` in `internal/library/move.go`, `retired.go`; the queue in `internal/audiomove`, wired in `main.go`, Admin routes in `internal/server/hosting_admin_moves.go`, page in `MoveForm.tsx` and `MoveList.tsx`). Unpublish lists the files in `removed/<id>.json` (`internal/library/removed.go`) and the cleanup deletes them whatever their age; the Admin page lists Storages and Books (`internal/library/admin.go`, `components/LibraryAdmin.tsx`). Author verified T27 with a real Book on 2026-12-30.
- **Gates:** green on `main`. The flaky test in `ContinueConflict.test.tsx` was fixed in PR #100.
- **T4 result:** RustFS 1.0.7 behind Traefik passed every check of the spike (1.1.0 breaks OIDC sign-in to its console, rustfs/rustfs#10808). Not tried: a signed upload from another network, and a full run with the new cleanup.
- **Blocker:** none. A disk that deletes slowly: plan, "A slow Audio Storage".
- **Also done:** Hosting calls the action Delete, Studio keeps Unpublish; Studio notices a Book deleted on Hosting (`internal/publish/removed.go`) and asks the same question with the freed space.
- **Next:** none (closed).

# Handoff 037

Updated after every task, in the same commit as its tick in `tasks.md`. At most 10 lines below this one.

- **Read:** `AGENTS.md`, `spec.md`, `plan.md`, `tasks.md`, ADR-0014.
- **Branch / PR:** `feat/move-audio` (PR 5 of the plan, no pull request yet). PR #95 to #99 are merged.
- **Done:** T1 to T25 (`ErrAudioMoving`, 409 `audio_moving`) (`MoveAudio` in `internal/library/move.go`, `retired.go`; the queue in `internal/audiomove`, wired in `main.go`, Admin routes in `internal/server/hosting_admin_moves.go`, page in `MoveForm.tsx` and `MoveList.tsx`). Unpublish lists the files in `removed/<id>.json` (`internal/library/removed.go`) and the cleanup deletes them whatever their age; the Admin page lists Storages and Books (`internal/library/admin.go`, `components/LibraryAdmin.tsx`).
- **Gates:** green on `main`. `ContinueConflict.test.tsx` failed once on a slow CI runner and passed on the rerun.
- **T4 result:** RustFS 1.0.7 on the author's NAS behind Traefik (1.1.0 breaks OIDC sign-in, rustfs/rustfs#10808) passed every check from home. The author waived the run from a phone's network: Traefik's log shows requests from the internet reaching RustFS, and a 100 MB upload held to 97 s got through (`readTimeout` works). Not tried: a signed upload from outside. A full run with the new cleanup was not repeated.
- **Deployed:** Hosting with several Storages (f52ad3e) runs with a further Storage configured, and both Storages show as reachable; no Book is on the further one yet.
- **Blocker:** none. OIDC sign-in to the console is set aside. This disk deletes slowly: plan, "A slow Audio Storage".
- **Also done:** Hosting calls the action Delete, Studio keeps Unpublish; Studio notices a Book deleted on Hosting (`internal/publish/removed.go`) and asks the same question with the freed space.
- **Next:** T26. Move Audio was checked on two local RustFS 1.1.0 stores over https: there and back, a store stopped and Hosting restarted mid-move, and the page at 320 px and wide.

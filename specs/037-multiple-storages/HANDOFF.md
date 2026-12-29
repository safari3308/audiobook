# Handoff 037

Updated after every task, in the same commit as its tick in `tasks.md`. At most 10 lines below this one.

- **Read:** `AGENTS.md`, `spec.md`, `plan.md`, `tasks.md`, ADR-0014.
- **Branch / PR:** none open. PR #95 to #100 are merged; the code of this spec is complete.
- **Done:** T1 to T26 (`ErrAudioMoving`, 409 `audio_moving`) (`MoveAudio` in `internal/library/move.go`, `retired.go`; the queue in `internal/audiomove`, wired in `main.go`, Admin routes in `internal/server/hosting_admin_moves.go`, page in `MoveForm.tsx` and `MoveList.tsx`). Unpublish lists the files in `removed/<id>.json` (`internal/library/removed.go`) and the cleanup deletes them whatever their age; the Admin page lists Storages and Books (`internal/library/admin.go`, `components/LibraryAdmin.tsx`).
- **Gates:** green on `main`. The flaky test in `ContinueConflict.test.tsx` was fixed in PR #100.
- **T4 result:** RustFS 1.0.7 on the author's NAS behind Traefik (1.1.0 breaks OIDC sign-in, rustfs/rustfs#10808) passed every check from home. The author waived the run from a phone's network: Traefik's log shows requests from the internet reaching RustFS, and a 100 MB upload held to 97 s got through (`readTimeout` works). Not tried: a signed upload from outside. A full run with the new cleanup was not repeated.
- **Deployed:** Hosting with several Storages (f52ad3e) runs with a further Storage configured, and both Storages show as reachable; no Book is on the further one yet.
- **Blocker:** none. OIDC sign-in to the console is set aside. This disk deletes slowly: plan, "A slow Audio Storage".
- **Also done:** Hosting calls the action Delete, Studio keeps Unpublish; Studio notices a Book deleted on Hosting (`internal/publish/removed.go`) and asks the same question with the freed space.
- **Next:** T27 (the author). A follow-up spec is being designed, nothing written yet. Agreed so far: any number of Storages of kind S3 or a disk of the server, any of them the default for text, set up on the Admin page and kept in SQLite with secrets encrypted by a master key; an Admin page laid out for desktop that still works on a phone. Open: where the master key lives, import of the present environment settings, a common driver API and plugins.

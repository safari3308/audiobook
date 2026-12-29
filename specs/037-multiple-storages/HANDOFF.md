# Handoff 037

Updated after every task, in the same commit as its tick in `tasks.md`. At most 10 lines below this one.

- **Read:** `AGENTS.md`, `spec.md`, `plan.md`, `tasks.md`, ADR-0014.
- **Branch / PR:** `feat/choose-audio-storage`, PR #98 (PR 3 of the plan); first blind review (b43788a) fixed, no blocker. PR #95, #96 and #97 are merged.
- **Done:** T1 to T15. `usedBytes` is `null` when not known. Studio asks `GET /api/studio/books/{id}/publish/storages` (`internal/publish/places.go`) and sends `audioStorage`; the Publish tab offers the choice (`components/AudioStorage.tsx`, `hooks/usePublishStorages.ts`), the player says when audio cannot be reached (`lib/audioFallback.ts`), both with Vietnamese strings.
- **Gates:** green on this branch. A Storage is refused as too small only when the audio is over its whole limit; less free space is a warning.
- **T4 result:** RustFS 1.0.7 on the author's NAS behind Traefik (1.1.0 breaks OIDC sign-in, rustfs/rustfs#10808) passed every check from home. The author waived the run from a phone's network: Traefik's log shows requests from the internet reaching RustFS, and a 100 MB upload held to 97 s got through (`readTimeout` works). Not tried: a signed upload from outside. A full run with the new cleanup was not repeated.
- **Blocker:** none. OIDC sign-in to the console is set aside. This disk deletes slowly: plan, "A slow Audio Storage".
- **Next:** T16: merge PR #98 once the review is settled. Vietnamese strings, gates and the browser check (local Studio and Hosting over an in-memory S3 fake; the app has a dark theme only) are done.

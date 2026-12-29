# Handoff 037

Updated after every task, in the same commit as its tick in `tasks.md`. At most 10 lines below this one.

- **Read:** `AGENTS.md`, `spec.md`, `plan.md`, `tasks.md`, ADR-0014.
- **Branch / PR:** `feat/s3spike-any-endpoint` (from docs PR #95); PR not open yet.
- **Done:** T1 (`scripts/s3spike`, `library.NewObjectClient`).
- **Gates:** Go gates green for T1.
- **Open findings / blockers:** none. PR 2 to 5 wait for T4 (the author runs the spike against RustFS on the NAS).
- **Next:** T2 (`deploy/rustfs/`, DEPLOY.md section).

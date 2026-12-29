# Handoff 037

Updated after every task, in the same commit as its tick in `tasks.md`. At most 10 lines below this one.

- **Read:** `AGENTS.md`, `spec.md`, `plan.md`, `tasks.md`, ADR-0014.
- **Branch / PR:** `feat/audio-storages` (PR 2, no code and no pull request yet). PR #95 and #96 are merged.
- **Done:** T1 to T3. The spike passed against a local RustFS 1.1.0 with its own TLS.
- **Gates:** green on `main`.
- **Blocker:** T4. The author installs RustFS by `deploy/DEPLOY.md` and runs the spike. Not verified yet: a real Traefik, its read timeout, DNS, the router, the NAS.
- **Next:** T4. Any `FAIL`: stop and decide again (plan, "Spike"). No `FAIL`: tick T4 and start T5 and T6 on this branch.

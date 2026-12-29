# Handoff 037

Updated after every task, in the same commit as its tick in `tasks.md`. At most 10 lines below this one.

- **Read:** `AGENTS.md`, `spec.md`, `plan.md`, `tasks.md`, ADR-0014.
- **Branch / PR:** `feat/s3spike-any-endpoint`, PR #96 (stacked on docs PR #95 until that is squash-merged).
- **Done:** T1 (`scripts/s3spike`), T2 (`deploy/rustfs/`, DEPLOY.md). Spike passed against local RustFS 1.1.0 (own TLS, no Traefik).
- **Gates:** Go gates green.
- **Open findings / blockers:** not verified: the Traefik labels and timeout on a real Traefik. PR 2 to 5 wait for T4.
- **Next:** T3: blind review of PR #96, fixes, merge; first `git rebase --onto origin/main 709a561` once #95 is merged.

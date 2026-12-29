# Handoff 037

Updated after every task, in the same commit as its tick in `tasks.md`. At most 10 lines below this one.

- **Read:** `AGENTS.md`, `spec.md`, `plan.md`, `tasks.md`, ADR-0014.
- **Branch / PR:** `feat/audio-storages` (PR 2, no code and no pull request yet). PR #95 and #96 are merged.
- **Done:** T1 to T3, T4a (`-quick`, a cleanup that only stops when nothing is deleted for 5 minutes). The spike passed against a local RustFS 1.1.0 with its own TLS.
- **Gates:** green on `main`.
- **T4 so far:** RustFS 1.0.7 on the author's NAS behind Traefik (1.1.0 breaks OIDC sign-in, rustfs/rustfs#10808). From the home network every contract check passed; the cleanup FAILED: it ran out of its 10 minutes, because this disk deletes slowly (plan, "A slow Audio Storage"). The new `-quick` run passed from home, cleanup included, while the disk was busy.
- **Blocker:** T4 is open: the spike from outside the home network with `-size-mib 100 -quick`, and once from inside without `-quick`. OIDC sign-in to the console is set aside and does not block.
- **Next:** the rest of T4. A `FAIL` of a contract check: stop and decide again. None: tick T4 and start T5 and T6 on this branch.

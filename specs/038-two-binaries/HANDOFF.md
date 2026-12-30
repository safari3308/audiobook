# Handoff 038

Updated after every task, in the same commit as its tick in `tasks.md`. At most 10 lines below this one. Nothing about anybody's own installation belongs here.

- **Read:** `AGENTS.md`, `spec.md`, `plan.md`, `tasks.md`, ADR-0016. The workflow (coding subagent, pull request, blind review, fixes, squash-merge) is in the `AGENTS.md` of the workspace, section "Delivery Workflow".
- **State:** T1 done on `refactor/two-binaries` (`internal/server` split into `web`, `studio`, `hosting`; cross-side tests remain in `internal/server` as `server_test`; still one binary).
- **Branch:** `refactor/two-binaries` in the `audiobook-two-binaries` worktree.
- **Next:** T2 (`internal/config` split into shared, `studio` and `hosting`; old mode settings, FR-3).
- **After this spec:** 039 (Storages on the Admin page) is written; ask the author to approve it before its T1. Then 040 (Admin layout), to be designed with a prototype first.
- **Open from 037:** T27, the author tries publish, Delete and Move Audio with a real Book. Faults found there come first.

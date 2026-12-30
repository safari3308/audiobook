# Handoff 038

Updated after every task, in the same commit as its tick in `tasks.md`. At most 10 lines below this one. Nothing about anybody's own installation belongs here.

- **Read:** `AGENTS.md`, `spec.md`, `plan.md`, `tasks.md`, ADR-0016. The workflow (coding subagent, pull request, blind review, fixes, squash-merge) is in the `AGENTS.md` of the workspace, section "Delivery Workflow".
- **State:** T1–T4 done on `refactor/two-binaries` (`TestCommandDependenciesStaySeparated` enforces FR-2 via `go list`).
- **Branch:** `refactor/two-binaries` in the `audiobook-two-binaries` worktree.
- **Next:** T5 (Makefile, Dockerfile with link, CI; FR-5 to FR-7; build and start image), then T6 (docs/help).
- **After this spec:** 039 (Storages on the Admin page) is written; ask the author to approve it before its T1. Then 040 (Admin layout), to be designed with a prototype first.
- **Open from 037:** T27, the author tries publish, Delete and Move Audio with a real Book. Faults found there come first.

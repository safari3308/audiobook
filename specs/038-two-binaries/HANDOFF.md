# Handoff 038

Updated after every task, in the same commit as its tick in `tasks.md`. At most 10 lines below this one. Nothing about anybody's own installation belongs here.

- **Read:** `AGENTS.md`, `spec.md`, `plan.md`, `tasks.md`, ADR-0016. The workflow (coding subagent, pull request, blind review, fixes, squash-merge) is in the `AGENTS.md` of the workspace, section "Delivery Workflow".
- **State:** T1–T3 done on `refactor/two-binaries` (`cmd/audiobook` is Studio, `cmd/audiobook-hosting` is Hosting; FR-1/FR-3/FR-4 in place; `PeekMode` removed).
- **Branch:** `refactor/two-binaries` in the `audiobook-two-binaries` worktree.
- **Next:** T4 (dependency test for both commands, FR-2), then T5 (Makefile, Dockerfile with link, CI) and T6 (docs/help).
- **After this spec:** 039 (Storages on the Admin page) is written; ask the author to approve it before its T1. Then 040 (Admin layout), to be designed with a prototype first.
- **Open from 037:** T27, the author tries publish, Delete and Move Audio with a real Book. Faults found there come first.

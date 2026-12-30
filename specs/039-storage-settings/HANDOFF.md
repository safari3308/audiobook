# Handoff 039

Updated after every task, in the same commit as its tick in `tasks.md`. At most 10 lines below this one. Nothing about anybody's own installation belongs here.

- **Read:** `AGENTS.md`, `spec.md`, `plan.md`, `tasks.md`, ADR-0015, ADR-0014.
- **State:** T1–T14 done; PR 4 (`feat/storage-admin`) folds in PR 3 non-blocker carryovers, adds `/api/admin/storages*` and `/api/admin/storage-kinds` routes with audit logging (field names only) and guard tests, exposes `freeBytes` for folder Storages, adds the responsive Admin Storage UI with dynamic kind-driven form, write-only secret inputs, takeover/remove dialogs, env/master-key banners, non-ready `LibraryPage` states, and `vi` translations.
- **Next:** review and merge PR 4 (T15), then T16 author acceptance check.
- **After this spec:** 040, an Admin area laid out for wide screens that folds down to a phone (menu: Storages, Books, moves, Studios). A prototype comes first.

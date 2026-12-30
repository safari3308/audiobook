# Handoff 039

Updated after every task, in the same commit as its tick in `tasks.md`. At most 10 lines below this one. Nothing about anybody's own installation belongs here.

- **Read:** `AGENTS.md`, `spec.md`, `plan.md`, `tasks.md`, ADR-0015, ADR-0014.
- **State:** T1–T12 done; PR 3 (`feat/storage-settings`) adds `internal/secretbox`, `internal/storagesettings` (`storages` table, validation, checks, one-time env import, read-only fallback, takeover, background opener), runtime add/update/remove and `takesAudio` in `internal/library`, 503 non-ready responses, and docs.
- **Next:** review and merge PR 3, then start PR 4 (T13–T15: Admin routes and UI) on `feat/storage-admin`.
- **After this spec:** 040, an Admin area laid out for wide screens that folds down to a phone (menu: Storages, Books, moves, Studios). A prototype comes first.

# Handoff 043 — Studio SQLite Book Storage

- **Repo:** `audiobook` (branch: `feat/043-studio-sqlite-store`)
- **PR:** PR 2 open for review (no issue id)
- **Completed:** `T4` (PR #115 merged); `T5` (`internal/book.Store`, history, undo snapshots on `studio.db` + `NewStoreWithDB`/`DB()`/`Close()` + `ChapterContentReads`); `T6` (`internal/narrate` records/timings on SQLite, indexed `Manager.Chapters`, `IncrementalVacuum`); `T7` (`MigrateLegacy` + `cmd/audiobook` wiring); extracted `internal/credits` to keep `cmd/audiobook-hosting` free of `internal/studiodb`/`internal/book`
- **Gate status:** `gofmt -l .`, `go vet ./...`, `go test -race ./...` (incl. `TestCommandDependenciesStaySeparated`), `CGO_ENABLED=0 go build ./...` all pass
- **Coverage:** `internal/credits` 100.0%, `internal/narrate` 89.9%, `cmd/audiobook` 88.1%, `internal/studiodb` 86.7%, `internal/book` 86.6%
- **Next step:** Blind review & merge PR 2 (`T8`), then PR 3 (`feat/043-studio-sqlite-backup`, tasks `T9`–`T10`)

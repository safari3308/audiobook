# HANDOFF — Spec 044 (Split Book & Series)

- Repo/branch: `audiobook` on `feat/044-split-book-and-series-backend` (from `main`)
- Status: T1–T3 done; PR 1 ready for blind review (T4 in progress)
- Scope: `studiodb` migration v2, `book` series + `Store.SplitBook`, `library`/`publish` series fields, Studio `PUT`/`split-book`, Hosting `GET /api/library`
- Gates: `gofmt -l .` clean, `go vet ./...` clean, `go test -race ./...` passed (1726 passed / 40 pkgs), `CGO_ENABLED=0 go build ./...` clean
- Coverage: `SplitBook` 82.4%, `CleanSeries` 100%, `Update` 90.6%, `splitBook` 100%, `updateMetadata` 100%, `validateSeries` 100%, Hosting `list` 92.3%, overall 85.5%
- Follow-ups: Backup/restore (`internal/backup/sqlite.go`) does not yet copy `series`/`series_index` columns (defaults preserve backward compat)
- Next step: Blind review of PR 1, fix findings if any, squash-merge, then start PR 2 (`feat/044-split-book-and-series-ui`)

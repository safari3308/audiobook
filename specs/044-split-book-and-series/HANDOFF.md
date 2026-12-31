# HANDOFF — Spec 044 (Split Book & Series)

- Repo/branch: `audiobook` on `feat/044-split-book-and-series-backend` (PR #118)
- Status: T1–T3 done; blind review findings (2 major, 2 minor) fixed; ready to squash-merge (`T4` pending merge)
- Fixes: schema-aware `series`/`series_index` backup/restore + digest; `outdatedHosting` checks `Series`/`SeriesIndex`; `library.validateSeries` rejects untrimmed/orphan index; `publish.newOutline` cleans series leniently; `SplitBook` skips zero-byte covers
- Gates: `gofmt -l .` clean, `go vet ./...` clean, `go test -race ./...` passed (1731 passed / 40 pkgs), `CGO_ENABLED=0 go build ./...` clean
- Next step: Squash-merge PR #118, check off `T4`, and start PR 2 (`feat/044-split-book-and-series-ui`)

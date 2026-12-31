# HANDOFF — Spec 045 (Markdown Round-trip)

- **Repo:** `audiobook`
- **Branch:** `feat/045-markdown-round-trip-backend`
- **PR:** PR 1 (see branch push / `gh pr list`)
- **Completed:** T1 (`internal/book/markdown.go`), T2 (`internal/book/markdown_diff.go`, `saveTextLocked`), T3 (`internal/server/studio/markdown.go`, `editor.go`, `activity.go`, unit/handler/boundary tests)
- **Gates:** `gofmt`, `go vet`, `go test -race` (39/40 pkgs in full run + `internal/book` 307/307), `CGO_ENABLED=0 go build` green; coverage >= 87% on all new funcs (studio `markdown.go` 100%)
- **Open findings / blockers:** none
- **Next step:** Run blind review on PR 1, apply fixes, merge, then start PR 2 (`feat/045-markdown-round-trip-ui`) — T5..T7
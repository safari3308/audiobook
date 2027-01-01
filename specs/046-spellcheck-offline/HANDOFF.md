# Handoff — Spec 046 (Offline EN/VI Spell Check)

- **Repo:** `audiobook`
- **Branch / PR:** `feat/046-spellcheck-offline-backend` (PR 1 opening, pending blind review)
- **Completed:** Design agreed (`grill-with-docs`), ADR-0019, `GLOSSARY.md`, `docs/roadmap.md`, `specs/046-spellcheck-offline/{spec,plan,tasks}.md`, **T1–T3** (`internal/spellcheck`, `studiodb` migration v3, `backup` v2, `book/dictionary.go`, `server/studio/spellcheck.go`, Data section in `web/public/third-party-notices.txt`)
- **Gate status:** `gofmt -l .`, `go vet ./...`, `CGO_ENABLED=0 go build ./...` pass; `go test -race -cover`: `internal/spellcheck` 88.2%, `internal/studiodb` 87.7%, `internal/backup` 81.5%, `internal/book` 88.4%, `internal/server/studio` 92.0%, `internal/server` (`TestCommandDependenciesStaySeparated`) pass
- **Open findings / blockers:** None
- **Next step:** Complete **T4** (blind review, fix any findings, squash-merge PR 1), then branch `feat/046-spellcheck-offline-ui` for **T5–T8**

# Implementation Plan: [FEATURE]

**Branch**: `[###-feature-name]` | **Date**: [DATE] | **Spec**: [spec.md](./spec.md)  
**Input**: Feature specification from `specs/[###-feature-name]/spec.md`

## Summary

[Extract from feature spec: primary requirement + technical approach in 2–4 sentences.]

## Technical Context

- **Backend**: Go 1.26 (`CGO_ENABLED=0`), SQLite (`modernc.org/sqlite`), stdlib `net/http`, gRPC/Protobuf
- **Frontend**: React 19, TypeScript, Tailwind CSS v4, Lingui i18n (`en` / `vi`), Vitest
- **Target Packages**: [e.g., `internal/queue`, `internal/server`, `internal/subtitle`, `web/src/components`]
- **Storage / Schema Impact**: [e.g., SQLite migration / `config.json` compatibility / none]
- **Constraints**: Pure Go (`CGO_ENABLED=0`), filesystem confinement (`allowed_fs_roots`), >= 80% statement coverage

## Constitution Check

*Verify compliance with `.specify/memory/constitution.md` before writing code:*

- [ ] **Pure Go (`CGO_ENABLED=0`)**: No CGO dependencies introduced
- [ ] **Language & i18n**: Code/commits/logs in English; UI strings wrapped in Lingui macros (`en` + `vi` catalogs updated)
- [ ] **Security & Confinement**: Paths validated against `allowed_fs_roots`/`workdir`; no secrets leaked in API responses
- [ ] **Backward Compatibility**: Existing `dubber.db` and `config.json` fields preserved
- [ ] **Test Coverage**: Unit tests planned for >= 80% statement coverage using deterministic mocks

## Project Structure & File Changes

### Documentation (`specs/[###-feature-name]/`)
- `spec.md` — Feature specification
- `plan.md` — This implementation plan
- `tasks.md` — Dependency-ordered task list

### Source Code Changes
- `internal/[pkg]/[file].go` — [Purpose]
- `internal/[pkg]/[file]_test.go` — [Unit tests]
- `web/src/[path]/[file].tsx` — [UI changes if applicable]

## Verification Plan

```bash
# Frontend (if web/ changed)
(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep

# Backend
go vet ./...
go test -race -coverprofile=coverage.out ./internal/[pkg]
go tool cover -func=coverage.out
go test -race ./...
CGO_ENABLED=0 go build -o bin/audiobook ./cmd/audiobook
```

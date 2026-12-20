# Tasks: [FEATURE NAME]

**Input**: Design documents from `specs/[###-feature-name]/`  
**Prerequisites**: `plan.md` (required), `spec.md` (required)

**Format**: `[ID] [P?] [Story?] Description`
- **[P]**: Can run in parallel (different files, no dependencies)
- **[US#]**: Maps task to User Story # in `spec.md`

---

## Phase 1: Setup & Preparation

- [ ] T001 Create feature branch `<type>/<issue-id>-<short-kebab-summary>` from `main`
- [ ] T002 Review existing tests and interfaces in target packages

## Phase 2: Foundational (Blocking Prerequisites)

- [ ] T003 [P] Add/update types, config fields, or SQLite schema migrations
- [ ] T004 [P] Add unit tests for foundational helpers

## Phase 3: User Story 1 - [Title] (Priority: P1)

**Goal**: [Brief summary]  
**Independent Test**: [How to verify US1 alone]

- [ ] T005 [P] [US1] Implement backend logic in `internal/...`
- [ ] T006 [P] [US1] Add deterministic unit tests in `internal/.../*_test.go` (>= 80% coverage)
- [ ] T007 [US1] Wire HTTP/SSE endpoints in `internal/server/`
- [ ] T008 [US1] Update React UI + Lingui `en`/`vi` catalogs in `web/src/`

## Phase 4: Verification & Polish

- [ ] T009 Run `go vet ./...`, `go test -race ./...`, and verify `>= 80%` coverage
- [ ] T010 Run `(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep` (if `web/` changed)
- [ ] T011 Build binary with `CGO_ENABLED=0 go build -o bin/audiobook ./cmd/audiobook`

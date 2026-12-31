# Audiobook Constitution

## Core Principles

### I. Language and Process (NON-NEGOTIABLE)
- Code, comments, logs, docs, commits, PRs and issues are written in English, even when the discussion is in Vietnamese.
- Conventional Commits (`<type>(<scope>): <summary>`). Branch from an up-to-date `main` as `<type>/<issue-id>-<short-kebab-summary>`. One issue, one branch, one PR with `Fixes #<id>`. No direct commits to `main`; a PR is reviewed before merge.
- Work is spec-driven: each slice has `specs/<NNN>-<name>/spec.md`, `plan.md` and `tasks.md` before implementation.
- `GLOSSARY.md` is the vocabulary: use its terms in code, UI strings and docs. Decisions that are hard to reverse, surprising and a real trade-off get an ADR in `docs/adr/`.

### II. Two Binaries, Loosely Coupled
- One repository and one Go module build two binaries: `cmd/audiobook` (**Studio**) and `cmd/audiobook-hosting` (**Hosting**), sharing one React app for now (ADR-0016). Routes and packages of the other side are not included; a dependency test enforces it.
- **Hosting** works without Studio and never depends on the TTS service or ffmpeg. **Studio** works without Hosting.
- Studio uses the TTS service only through its public gRPC/HTTP contract (gRPC preferred, HTTP fallback, bearer token).

### III. Pure Go, External ffmpeg Only in Studio
- `CGO_ENABLED=0` for every build. Use `modernc.org/sqlite`, the standard library and pure-Go parsers.
- Studio may execute `ffmpeg`/`ffprobe` as external programs (audio encoding). Hosting must not.
- The UI is embedded with `//go:embed all:dist`; `web/dist/.gitkeep` survives builds.

### IV. The Book Package Is the Source of Truth
- A published **Book** is a self-contained package (manifest, chapter text, audio, timing, cover). Publish copies it as-is; Hosting serves it unchanged. On filesystem **Storage** the package is a folder; on object **Storage** its files are content-addressed blobs plus a manifest (ADR-0005).
- SQLite holds app state (Listener **Progress**, Studio jobs, publish state) and, in **Studio**, the working copy of **Books** (metadata, **Chapter** text, precomputed stats, **Versions**, undo snapshots, narration records and timings in `studio.db`) while binary media (**Cover**, audio **Parts**, **Chunk cache**) stays on the filesystem (ADR-0018, amended 2026-12-31 with spec 043).
- Local deletion in Studio never touches Hosting. Unpublish is a separate, explicit action.

### V. Security and Secrets
- Hosting authenticates **Listeners** through OIDC (Zitadel). Authorization is fail-closed: no role claim and no listed email means denied.
- Studio binds to `127.0.0.1` by default. It may be reached under a public name only through a TLS-terminating proxy and with OIDC sign-in on every route, for an Admin (ADR-0011, amended 2026-12-23 with spec 029). Hosting listens on plain HTTP behind a TLS-terminating reverse proxy; it trusts `X-Forwarded-*` only from configured proxies, and its session cookies are `Secure`, `HttpOnly` and `SameSite`.
- Studio publishes only to an `https` target (plain `http` only for loopback). The one authentication bypass allowed is a development flag that works only when Hosting is bound to loopback.
- TTS token, publish token, OIDC secrets and session keys come only from environment or config, are never logged, and are never returned by any API. Config files are written `0600`. One exception: Hosting returns a new Studio Token once, in the answer to a valid Pairing Code (ADR-0010). Amended 2026-12-23 with spec 027. A second one, for credentials of a **Storage** only: Hosting may keep them in its database, encrypted with a master key that comes from the environment or a file, and never returns them (ADR-0015). Amended 2026-12-29 with spec 039.
- With filesystem **Storage**, all file access is confined to the data directory or the storage root set by the installer (ADR-0015), with path-traversal and symlink checks. With object **Storage**, the bucket is private, access is by short-lived presigned URLs only, and credentials stay on Hosting. Uploads are size-limited and verified (hash or size plus ETag).

### VI. Frontend Standards
- **Hosting** is mobile first with an installable PWA and offline playback. **Studio** is desktop only (minimum width 1024 px, compact density, no mobile layout). Amended 2026-12-21 with spec 011.
- Package manager is `pnpm`. Components are presentational; fetching, state and logic live in hooks and `utils/`. Tailwind only; no static inline styles.
- Every UI string uses Lingui macros with `en` source and `vi` catalog.

### VII. Testing and Verification Gates (NON-NEGOTIABLE)
- At least 80% coverage on new or modified code (backend and frontend). External services (TTS, OIDC, dictionaries, ffmpeg) are mocked; live tests sit behind explicit env vars.
- Before completing work: `gofmt -l .` (must print nothing), `go vet ./... && go test -race ./... && CGO_ENABLED=0 go build ./...`, and when `web/` changed `(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep`.
- Never commit books, audio, databases, `bin/`, `dist/`, `config.json`, `.env` or fonts.

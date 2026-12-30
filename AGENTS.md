# AGENTS.md — `audiobook`

Go + React app that turns ebooks into audiobooks (**Studio**, desktop, local) and serves them to phones (**Hosting**, mobile PWA, behind OIDC). Two binaries from one repository (ADR-0016). Run `git`, build and test commands inside the repository root.

---

## 1. Read First

1. `.specify/memory/constitution.md` — the non-negotiable rules. This guide summarizes them and cites the principle as `(Constitution <N>)`; if the two disagree, the constitution wins.
2. `GLOSSARY.md` — the vocabulary (**Book**, **Part**, **Listener**, **Storage**, **Progress**...). Use these terms in code, UI strings and docs.
3. `docs/adr/` — decisions already made (two binaries, filesystem Book package, AAC/M4A, revisioned Progress, pluggable Storage, SSE, EPUB export).
4. `docs/roadmap.md`, then the slice's `specs/<NNN>-*/` (`spec.md`, `plan.md`, `tasks.md`).

---

## 2. Language & Process

- **English only** for code, comments, logs, docs, commits, PRs and issues, even when the chat is in Vietnamese. (Constitution I)
- **Spec-driven:** no implementation before `specs/<NNN>-<name>/{spec.md,plan.md,tasks.md}` exist. A decision that is hard to reverse, surprising and a real trade-off gets an ADR in `docs/adr/NNNN-<title>.md`.
- **Git:** Conventional Commits `<type>(<scope>): <summary>`; branch from up-to-date `main` as `<type>/<issue-id>-<short-kebab-summary>`; one issue, one branch, one PR with `Fixes #<id>`; no direct commits to `main`; review before merge.
- **Never commit** books, audio, databases, `bin/`, `dist/`, `config.json`, `.env`, fonts. `web/dist/.gitkeep` is the only tracked file under `web/dist/`.

---

## 3. Architecture & Directory Layout

```text
audiobook/
├── .specify/memory/constitution.md
├── specs/                  # One folder per slice (001 skeleton .. 011 Studio desktop layout)
├── docs/
│   ├── adr/                # Architecture Decision Records
│   ├── design/             # Studio designs (Stitch exports, DESIGN.md)
│   └── roadmap.md          # Slices, "not in v1", open facts
├── cmd/
│   ├── audiobook/          # Studio entrypoint: flags, config, wiring; setup, tts, backup, restore commands
│   └── audiobook-hosting/  # Hosting entrypoint: flags, config, wiring, storage selection; storage command
├── internal/
│   ├── config/             # Shared config helpers + config/studio (settings file, voices, TTS) + config/hosting (LoadStorage)
│   ├── setup/              # Studio only: first-run questions, `audiobook setup`, copy of the old ./data Books
│   ├── backup/             # Studio only: `audiobook backup` and `restore`, recovery of an interrupted restore
│   ├── disk/               # Lock on the data folder, free space, writing folders through to disk
│   ├── server/             # web/ (shared HTTP/SPA helpers), studio/ (Studio handlers), hosting/ (Hosting handlers)
│   ├── auth/               # Both modes: OIDC (Zitadel), signed session cookie, roles; Studio's has its own app, cookies and Admin only
│   ├── book/               # Book package on disk (ADR-0002); Studio edit, cover, bulk ops
│   ├── importer/           # EPUB / TXT / Markdown / PDF -> book.NewBook
│   ├── text/               # Raw text -> clean paragraphs and sentences
│   ├── narrate/            # Studio only: chunking, synthesis cache, Parts, AAC encoding (ffmpeg)
│   ├── tts/                # Clients for the two TTS APIs, `tts check`
│   ├── publish/            # Studio: build published Book and push to Hosting, pair with Hosting
│   ├── pairing/            # Hosting only: Pairing Codes and Studio Tokens (ADR-0010)
│   ├── library/            # Published Book: manifest, file rules, Storage (over internal/storage drivers)
│   ├── storage/            # Uniform Storage driver API (s3, folder, drivertest)
│   ├── secretbox/          # Hosting only: AES-256-GCM encryption for Storage secrets with master key (ADR-0015)
│   ├── storagesettings/    # Hosting only: storages table in app.db, env import, check, startup lifecycle (spec 039)
│   ├── audiomove/          # Hosting only: queue of Move Audio between Storages (spec 037), in app.db
│   ├── progress/           # Hosting: per-Listener revisioned Progress (SQLite)
│   ├── bookmark/           # Hosting: per-Listener Bookmarks, in the same app.db
│   ├── dictionary/         # Hosting: word lookup proxy with cache
│   └── version/            # Build version (-ldflags)
├── web/                    # React + TypeScript SPA, embedded into the binary
│   └── src/
│       ├── pages/          # Route-level screens
│       ├── components/     # Presentational components (props in, JSX + callbacks out)
│       ├── hooks/          # State, effects, fetching, player, timers (useBooks, usePlayer...)
│       ├── api/            # Typed HTTP clients
│       ├── lib/            # Pure helpers (chapterFilter, playback, offline, pwa...)
│       └── locales/        # Lingui catalogs: en (source), vi
├── deploy/                 # Dockerfile, compose.yml, DEPLOY.md, backup.sh (Hosting image, arm64)
├── scripts/                # Dev scripts
└── Makefile                # web, build, test, lint, run-studio, run-hosting, image, push-image
```

---

## 4. Two Binaries, One Repository (Constitution II)

| | Studio (`audiobook`) | Hosting (`audiobook-hosting`) |
| :-- | :-- | :-- |
| Run | `make run-studio` | `make run-hosting` |
| Audience | the author, desktop only (min width 1024 px) | Listeners on phones, installable PWA, offline playback |
| Binds | `127.0.0.1`; a public name only through a proxy, with sign-in (ADR-0011) | plain HTTP behind a TLS reverse proxy |
| Uses | `importer`, `narrate`, `tts`, `publish`, `book` | `auth`, `library`, `progress`, `dictionary` |
| External tools | `ffmpeg`/`ffprobe`, a TTS Service | none |

- Routes and packages of the other side are **not included**. Keep handlers in `internal/server/studio/` and `internal/server/hosting/`; shared helpers belong in `internal/server/web/`. `TestCommandDependenciesStaySeparated` enforces the boundary.
- Studio routes are registered on the `router` of `internal/server/studio`, inside the request check (spec 028). Never give them a mux of their own, and put nothing that answers requests around the check.
- With sign-in on (spec 029), every Studio route needs an Admin's session unless its pattern is in `openRoutes` (`internal/server/studio/signin.go`). Do not add to that list; the route walk in `internal/server/studio/signin_test.go` pins it. There is no exception for this machine. With sign-in off, Studio behaves as after spec 028.
- In the web app, Studio requests go through `fetch` (watched by `lib/session.ts`). A request that fails with 401 must lose nothing the author typed.
- **Hosting must never import or execute ffmpeg, `narrate` or `tts`**, and must work without Studio. Studio must work without Hosting.
- Local deletion in Studio never touches Hosting; unpublish is a separate explicit action. (Constitution IV)
- The **Book package** is the source of truth: publish copies it as-is, Hosting serves it unchanged. SQLite holds app state only (Progress, jobs, publish state).

---

## 5. Go Backend Rules

- **Layering:** `server` (handlers) -> domain packages (`book`, `narrate`, `publish`, `library`, `progress`...). No business logic in handlers; `cmd/` only wires.
- **Pure Go:** `CGO_ENABLED=0` always; `modernc.org/sqlite`, standard library, pure-Go parsers. UI embedded with `//go:embed all:dist`. (Constitution III)
- **Subprocesses:** only `internal/narrate` (Studio) runs `ffmpeg`/`ffprobe`. Use `exec.CommandContext(ctx, bin, args...)`; never `sh -c` with dynamic input.
- **Storage:** filesystem access is confined to the data dir or `AUDIOBOOK_STORAGE_ROOT` (ADR-0015) with path-traversal and symlink checks; object Storage is private and accessed with short-lived presigned URLs only (ADR-0005). Uploads are size-limited and verified.
- **Secrets:** TTS token, publish token, OIDC secrets, session keys and the Storage master key (`AUDIOBOOK_MASTER_KEY` / `AUDIOBOOK_MASTER_KEY_FILE`) come only from env/config/key file (`0600`), are never logged or returned by any API. Storage credentials may be kept in Hosting's `app.db`, encrypted via `internal/secretbox` with the master key, and are never returned (ADR-0015). Only exception: Hosting returns a new Studio Token once, for a valid Pairing Code (ADR-0010). Hosting auth is fail-closed. (Constitution V)
- **Streaming:** Studio live events use SSE (ADR-0006).

### TTS service contract

`internal/tts` holds the clients for the two TTS APIs behind one `tts.Service` interface: the Audiobook TTS API (default) and OpenAI-compatible servers (ADR-0012). `docs/tts-api.md` is the contract: change it with the client, and keep `examples/tone-service` passing `tts check`. The requests of the Audiobook TTS API and its cache key are pinned by tests. Never call the service from Hosting.

---

## 6. React Frontend Rules (Constitution VI)

- **Presentational components:** no `fetch`, `EventSource`, audio or storage logic inside `components/` or `pages/`; put it in `hooks/` (state, effects, API calls) and `lib/` (pure functions).
- **Tailwind only**, no static inline styles. Package manager is **`pnpm`**.
- **i18n:** every UI string uses Lingui macros; `en` is the source, `vi` is the catalog.
- **Studio** is desktop-only and compact; **Hosting** is mobile first.

---

## 7. Testing & Verification (Constitution VII, >= 80% on new/modified code)

**Run the program, `setup` and manual tests from an empty directory with a temporary `HOME`:** a first run copies `./data` of the current directory, which may hold real Books.

External services (TTS, OIDC, dictionaries, ffmpeg) are mocked; live tests sit behind explicit env vars. Before finishing, run in the repository root:

```bash
gofmt -l .   # must print nothing
go vet ./... && go test -race ./... && CGO_ENABLED=0 go build ./...
```

When `web/` changed:

```bash
(cd web && pnpm run lint && pnpm test && pnpm run build) && git checkout -- web/dist/.gitkeep
```

`make lint` and `make test` cover most of this; `make build` embeds the UI and writes `bin/audiobook` and `bin/audiobook-hosting`.

---

## 8. Gotchas

- `pnpm run build` empties `web/dist/`; restore the placeholder (`git checkout -- web/dist/.gitkeep`, or `make web`) or fresh clones stop compiling because of `go:embed`.
- Use `pnpm`, not `npm`.
- Do not set `audio.currentTime` before the source's `loadeddata`: iOS Safari, before an element's first play, never finishes such a seek and the position stops moving. Keep the place in `usePlayer`'s session until then (`placed`).
- After adding or updating a dependency, run `make notices` and commit `web/public/third-party-notices.txt`.
- The repository is meant for other people: no private service names, host names, local paths or text from real books.
- Studio layout targets >= 1024 px; do not add mobile breakpoints to Studio screens (spec 011).
- Hosting image is `linux/arm64`; `make push-image` refuses a dirty tree.
- Pick the right spec: Studio slices live in specs 002/003/010/011, Hosting slices in 004–007/009; check `docs/roadmap.md` for status before starting.

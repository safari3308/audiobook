# Spec 001: Skeleton (Studio and Hosting modes)

- **Issue:** #2
- **Roadmap slice:** 1
- **ADR:** [0001 one binary, two modes](../../docs/adr/0001-two-modes-one-binary.md)

## Goal

A runnable shell of the app: one Go binary that starts as **Studio** or **Hosting**, serves an embedded React UI, and proves that each mode exposes only its own routes. No product features yet.

## User Scenarios

1. The author runs `audiobook --mode studio` on a Mac. The server listens on loopback only and the browser shows a Studio shell.
2. The server owner runs `audiobook --mode hosting` (or the Docker image later). The server listens on all interfaces and the browser shows a mobile-first Hosting shell with bottom navigation.
3. A request for a Studio route against Hosting (and the reverse) gets `404`.
4. A starting binary with a missing or invalid mode refuses to start with a clear error.

## Functional Requirements

- **FR-1 Mode selection:** `--mode studio|hosting` or `AUDIOBOOK_MODE`. The flag wins over the environment. No default; a missing or unknown mode is an error.
- **FR-2 Listen address:** `--addr` or `AUDIOBOOK_ADDR`. Defaults: Studio `127.0.0.1:9393`, Hosting `0.0.0.0:8080`. Studio refuses a non-loopback address unless `AUDIOBOOK_ALLOW_INSECURE_LAN=true`.
- **FR-3 Data directory:** `--data-dir` or `AUDIOBOOK_DATA_DIR`, default `./data`. Created with `0700` permissions when missing.
- **FR-4 Routes:**
  - Both modes: `GET /healthz` (plain `ok`), `GET /api/info` (`{name, version, mode}`).
  - Studio only: `GET /api/studio/status`.
  - Hosting only: `GET /api/hosting/status`.
  - Any other `/api/*` path returns a JSON `404`.
- **FR-5 Embedded UI:** the built React app is embedded with `//go:embed all:dist`. Unknown non-API paths fall back to `index.html` for client-side routing. `web/dist/.gitkeep` keeps fresh clones compiling.
- **FR-6 Shutdown:** `SIGINT` or `SIGTERM` shuts the server down gracefully (5 s limit).
- **FR-7 Security headers:** every response carries `X-Content-Type-Options: nosniff` and `Referrer-Policy: no-referrer`.
- **FR-8 Web shell:** React 19, TypeScript, Tailwind 4 with the Nocturne Audio tokens from `docs/design/DESIGN.md`, Lingui with `en` and `vi` catalogs, React Router. The shell asks `/api/info` and renders the Studio or Hosting layout. Hosting shows a bottom navigation (Library, Reading, Downloads, Settings) with placeholder pages. Studio shows a header and a placeholder home.
- **FR-9 Language switch:** the UI language (`en`/`vi`) is switchable and remembered in `localStorage`.
- **FR-10 CI:** GitHub Actions builds the web app, runs lint, web tests, `go vet`, `go test -race` and a `CGO_ENABLED=0` cross-compile for linux/amd64, linux/arm64, darwin/arm64.

## Out of Scope

Books, TTS, publish, auth, PWA manifest and service worker, Docker image (slices 2 to 6).

## Success Criteria

- `go vet ./...`, `go test -race ./...`, web `lint`, `test` and `build` all pass with at least 80% coverage on new code.
- Studio refuses a non-loopback address by default; both modes return `404` for the other mode's routes.

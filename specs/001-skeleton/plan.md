# Plan: Skeleton

## Backend (Go 1.26, `CGO_ENABLED=0`)

- `cmd/audiobook/main.go`: thin entry point calling `run(ctx, args, getenv, stdout, webFS)`, which is unit-testable.
- `internal/config`: `Load(args, getenv)` returns a validated `Config{Mode, Addr, DataDir}`; `EnsureDataDir`.
- `internal/server`: `New(cfg, webFS, version)` returns an `http.Handler`. Routes registered per mode with the standard `http.ServeMux` (method patterns). SPA fallback handler. Security-header middleware.
- `internal/version`: `Version` set with `-ldflags`.
- `web/embed.go`: embeds `dist`.

## Frontend (`web/`)

- Vite 6, React 19, TypeScript, Tailwind 4, Lingui 6, React Router 7, Vitest 5 with Testing Library, ESLint 10 (same toolchain as go-dubber), `pnpm`.
- `src/api/info.ts` (fetch), `src/hooks/useAppInfo.ts`, `src/components/` presentational shells (`HostingShell`, `StudioShell`, `BottomNav`, `LanguageSwitch`), `src/pages/` placeholders, `src/i18n.ts`, `src/index.css` with the Nocturne tokens.

## Tooling

- `Makefile` targets: `web`, `build`, `test`, `lint`, `run-studio`, `run-hosting`.
- `.github/workflows/ci.yml`.

## Constitution check

- [x] Pure Go, no CGO. [x] English only, Lingui for every UI string. [x] Presentational components, logic in hooks. [x] No secrets, loopback default for Studio. [x] 80% coverage gate.

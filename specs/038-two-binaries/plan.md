# Plan 038

One pull request, `refactor/two-binaries`, in commits that each compile and pass the tests. Moves are commits of their own (`git mv`, then the package name), so that the review can tell moved code from changed code.

## Today

- `cmd/audiobook/main.go` (247 lines) reads the configuration and wires both modes; `backup.go`, `setup.go`, `tts.go` are Studio's, `pairing.go` too (it connects Studio to a Hosting); `storage.go` is Hosting's.
- `internal/server` holds `studio_*.go`, `hosting_*.go` and the shared `server.go` (router, `Deps`, `securityHeaders`, `spaHandler`, `writeJSON` and more). `Deps` mixes the services of both.
- `internal/config` parses both modes in one `Config`. `LoadStorage` is Hosting's, the settings file is Studio's.
- The image sets `AUDIOBOOK_MODE=hosting` and starts `/usr/local/bin/audiobook`.

## Target

| Package | Content |
|---|---|
| `internal/server/web` | what both need: security headers, the SPA handler, JSON helpers, errors, the info route |
| `internal/server/studio` | `studio_*.go` without the prefix, Studio's `Deps` and `New` |
| `internal/server/hosting` | `hosting_*.go` without the prefix, Hosting's `Deps` and `New` |
| `internal/config` | what both read: address, data folder, sign-in values, checks |
| `internal/config/studio`, `internal/config/hosting` | `Load` and the type of each side; the settings file, voices and TTS on Studio's, `LoadStorage` on Hosting's; `Mode` goes |

Nothing imports from `studio` into `hosting` or the other way round. What both turn out to need goes to `web`, only when both really use it.

## Points that need care

- `internal/config` imports `internal/tts` today, so one package for both sides would bring TTS code into Hosting and fail FR-2. That is why it is split.
- Studio answers only on its own address and refuses proxies, other sites and public names (specs 028, 029). `guarded` in `server.go` holds the order of these checks; it must be the same afterwards. The tests that walk over all recorded routes have to go along for each side.
- Hosting's guard order (same origin, sign-in, Admin) stays the same.
- The tests that prove that routes of the other mode are unreachable become the dependency test (`go list -deps`) plus one request per side to a route of the other.
- `-ldflags -X .../internal/version.Version` is needed in both builds.
- `docs/` or `deploy/` files that call `audiobook` in a container: look for each with `git grep`.
- `deploy/backup.sh` uses only `sqlite3` in the container; the service and container names do not change.

## Constitution

The text on two modes and one binary is changed with this spec (ADR-0016). The rules for Studio and Hosting themselves stay.

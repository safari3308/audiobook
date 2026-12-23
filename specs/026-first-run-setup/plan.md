# Plan 026

1. **Settings file (`internal/config`).** `config.json` is a flat JSON object. `settings.go` reads it (with file, line and setting in errors, never the content), tightens its permissions and updates named settings under a lock, keeping the others. `Load` resolves flag, environment, file and default for Studio; Hosting is as before. The home folder comes from `HOME` through `getenv` (`USERPROFILE` on Windows).
2. **Questions (`internal/setup`).** A `Terminal` interface supplied by the caller; `TTY` implements it with `golang.org/x/term`. `Run` asks, checks the TTS service, copies the Books on the first run and saves.
3. **Copy.** Temporary folder beside the target, copy, compare names, sizes and SHA-256, remove the empty target (which proves that it is still empty), move into place; take it back when the settings cannot be saved, unless it changed since.
4. **Commands (`cmd/audiobook`).** Studio by default, questions at the first start in a terminal, `audiobook setup`.
5. `make install`, README, roadmap.

## Extending the file (specs 027, 029)

A new setting is a `Setting...` constant and its check in `knownSettings`, its place in `Load`, and, when it is asked for, a step in `session.run`. A running Studio writes with `config.UpdateSettings(cfg.SettingsFile, ...)`; an empty value removes the setting. Spec 027 must note that a Studio which uses `./data` because there is no `config.json` must also save `dataDir` when it first writes the file, or the next start looks in `~/.audiobook/data`.

## Decisions

- **Unknown settings are kept and announced, not refused.** A newer version's file must not stop an older one, and a writer must not drop them.
- **A lock on the settings folder around read and rename.** Reading again alone leaves a short window in which two writers can undo each other.
- **The token is checked on the synthesis route with an empty request.** `/v1/info` is public in `vieneu-tts-service`, so it alone cannot show that a token is refused. An empty request synthesizes nothing, and only the answer 400 or 422 counts as a token that was taken.
- **Setup does not keep a saved token for a changed address.** It must be typed again.
- **Symbolic links are not followed by the copy, and stop it.** Skipping them would silently lose content.
- **Credentials, a query or a fragment in the TTS address are refused in Studio.** The address is printed as a default.

## Risks

- The first run copies only when `./data` is below the folder the app is started from. Started elsewhere, the settings are saved without Books and nothing is copied later.
- The running-Studio check only looks at the configured address.
- The copy of a large library takes its size twice on disk.

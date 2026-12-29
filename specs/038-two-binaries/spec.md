# Spec 038: Studio and Hosting as Two Binaries

Issue: none. Design: ADR-0016. A change of structure only: no feature, route, answer, setting or file format changes, except where stated here.

## Requirements

- **FR-1** `cmd/audiobook` builds Studio with the commands `setup`, `tts`, `backup` and `restore`. `cmd/audiobook-hosting` builds Hosting with the command `storage`.
- **FR-2** Hosting contains no code of `importer`, `narrate`, `tts`, `setup`, `backup`, `export`, `publish` or Studio's server. Studio contains none of `audiomove`, `pairing`, `progress`, `bookmark`, `dictionary` or Hosting's server. A test over the dependencies of both commands keeps it so. `book`, `text` and `library` are shared for now; Studio needs `library` for the publish protocol.
- **FR-3** `--mode` and `AUDIOBOOK_MODE` have no use any more. `audiobook` accepts `studio` and refuses `hosting` with "Hosting is now a program of its own: audiobook-hosting". `audiobook-hosting` accepts `hosting` and refuses `studio` in the same way. Any other value is an error, as before. Help does not show the flag.
- **FR-4** `audiobook storage ...` says that the command belongs to `audiobook-hosting`; `audiobook-hosting setup|tts|backup|restore` says the opposite. Nothing is run.
- **FR-5** An installation with the container image is updated by pulling it: same image name, environment, port, data folder, user and health check. In the image `audiobook` is a link to `audiobook-hosting`, so that documented commands such as `docker exec ... audiobook storage migrate` go on working.
- **FR-6** `make install` installs Studio as `audiobook`, as before. `make install-hosting` installs the other one. `make build` builds both.
- **FR-7** CI builds both for the platforms it builds today and names the files `audiobook-<os>-<arch>` and `audiobook-hosting-<os>-<arch>`.
- **FR-8** `/api/info` or whatever the web app reads its mode from still answers `studio` or `hosting`; the web app does not change.
- **FR-9** README, AGENTS.md, `deploy/`, the constitution and the help texts name the right program.

## Not in this spec

Two builds of the web app (spec 040); taking the S3 client out of Studio (comes with the drivers of spec 039); any clean-up that the move does not need.

## Acceptance

1. A Studio installed before is updated with `git pull && make install` and starts with its Books, settings and connection to Hosting.
2. A Hosting with the image is updated with an unchanged `.env` and compose file, and serves the same Books.
3. `audiobook --mode hosting` says which program to use and ends with an error.
4. Every test of before passes. Tests are moved, not deleted or weakened.

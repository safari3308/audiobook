# ADR-0016: Studio and Hosting Are Two Binaries of One Repository

- **Status:** Accepted
- **Date:** 2026-12-29
- **Supersedes:** ADR-0001

## Context

ADR-0001 put **Studio** and **Hosting** into one binary, because two were expected to duplicate the code of the Book package. In one Go module they share packages instead. Meanwhile the two have little in common at run time: **Hosting** faces the internet and carries import, narration and TTS code that it never runs, and what comes next (Storage settings, a master key, drivers, a larger Admin area) concerns **Hosting** only.

## Decision

- One repository and one Go module with two commands: `cmd/audiobook` is **Studio**, `cmd/audiobook-hosting` is **Hosting**.
- Shared code stays in shared packages. A test fails when **Hosting** depends on the packages of import, narration, TTS, setup, backup or Studio's server, and when **Studio** depends on those of **Hosting**.
- There is no mode any more. For existing installations each binary accepts its own old mode setting without effect and refuses the other one, naming the right binary.
- The names of the Studio command, of the container image and of all other settings do not change.
- The React app stays one project. It is built once until the Admin area is redone (spec 040).

Alternatives rejected:

- **One binary as before:** less release work, but **Hosting** keeps carrying Studio's code, and every Hosting-only feature reaches every Studio.
- **Build tags:** two programs from one entry point, and code that a plain `go test ./...` does not compile.
- **Two repositories:** a change of the publish protocol or the Book package would need two pull requests that match.

## Consequences

- A release builds two files. Someone who runs **Hosting** without the image has to install the new file.
- A route of the other side cannot be reached because it is not in the program, not because of a check.

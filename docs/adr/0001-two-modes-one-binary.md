# ADR-0001: One Binary, Two Modes (Studio and Hosting)

- **Status:** Superseded by ADR-0016 (2026-12-29)
- **Date:** 2026-12-20

## Context

Narration needs the TTS Service, which only runs well on the author's own computer. The self-hosted server is too weak for it and only has to serve finished audio.

## Decision

Ship one Go binary and one React app with `--mode studio|hosting`. **Studio** registers import, edit, narration and publish routes. **Hosting** registers library, reader, player, publish-receive and admin routes. Shared code (Book package format, manifest, storage) lives in common packages. Hosting has no ffmpeg or TTS dependency.

## Consequences

- One codebase, one release, one Book format shared by both sides.
- Mode-specific routes must be unreachable in the other mode, with tests for it.
- Two binaries were rejected: they would duplicate the Book package code and double the release work.

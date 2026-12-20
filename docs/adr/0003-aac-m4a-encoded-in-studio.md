# ADR-0003: Audio Is AAC-LC m4a, Encoded by ffmpeg in Studio Only

- **Status:** Accepted
- **Date:** 2026-12-20

## Context

The TTS service returns WAV only (about 5.5 MB per minute at 48 kHz mono); a 10-hour book would be about 3 GB. The project is pure Go (`CGO_ENABLED=0`) with no Go AAC or Opus encoder. Phones need background playback and lock-screen controls.

## Decision

Studio encodes each **Part** with ffmpeg to AAC-LC in an `.m4a` container, mono, 48 kbps (about 22 MB per hour). WAV is removed after encoding unless the author chooses to keep it. Hosting needs no ffmpeg. Studio requires ffmpeg on `PATH` and reports a clear error without it.

## Consequences

- Plays on iOS Safari, Android and desktop browsers without transcoding.
- Studio has one external dependency; Hosting has none.
- Opus was rejected for v1 because container support on iOS Safari is less reliable.

# Spec 036 — Vocadock Voice IDs

Vocadock, a TTS Service, names its voices `<engine>:<voice>` and lists its engines in `GET /v1/info`
(its spec 005, FR-8). Studio follows without making that form part of the Audiobook TTS API, whose voice
ids stay any string.

## Requirements

- **FR-1** A saved voice that the service does not list is shown as not available and the author is asked to
  choose again. No other voice is taken in its place.
- **FR-2** With the Audiobook TTS API, audio and cached passages recorded as `X` count as the voice
  `vieneu:X`, and only that: nothing becomes outdated or is narrated again because of the new spelling.
- **FR-3** Any other change of voice, `phonon:X` included, makes audio outdated as before.
- **FR-4** The Introduction does not say the engine part of a VieNeu voice.
- **FR-5** `audiobook tts check` reads `engines` of `GET /v1/info`, and still `engine` and `model`.

## Not in scope

- Rewriting saved Books or narration records.
- Voices added for the OpenAI-compatible API.

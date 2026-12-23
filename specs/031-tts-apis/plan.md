# Plan 031: Two TTS APIs (sections A to G)

Sections H (repository) and I (making it public) are a later pull request.

## Shape

- `internal/tts`: one interface, `Service` (`Ping`, `Voices`, `Synthesize`, `CacheScope`), with two clients over a shared connection type (`conn.go`: token, redirects, retries, redaction, Console monitor). `check.go` holds what setup and `audiobook tts check` ask of a service.
- `internal/wav`: WAV parsing moved here from `narrate`, so the client can refuse other formats with a sentence.
- `internal/config`: settings `ttsApi`, `ttsModel`, `addedVoices` (`voices.go`, written through the locked writer of spec 026, unknown fields kept, checked on read).
- `internal/server`: the only branch on the API is `Narration.Voices != nil` (voice routes, voice offered before narrating, preview errors).
- Cache key: unchanged for the Audiobook TTS API (empty scope). For the other one the scope (API, model, address) is put in front.

## Decisions

- A trailing `/v1` counts as the same address for a saved token.
- A redirect to another host name, or from https to http, is followed without the token; http to https on the same host keeps it.
- A 429 is retried like a 503, for both APIs.
- The first-run questions are asked until a setting they ask for is saved; a settings file that holds only added voices does not count.
- The voice list of an OpenAI-compatible service shows every added voice, those of other languages under their own heading, so each can be edited and removed.
- Removing a voice always asks, and names how many Books use it.
- A failure to read the added voices is reported apart from the state of the service (`voicesError`).

## Known limits

- Two services of the Audiobook TTS API with a voice of the same code share cached audio: keeping the old key and telling addresses apart are not both possible. The acceptance line "never share cached audio" therefore holds between an OpenAI-compatible service and any other.

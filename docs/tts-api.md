# TTS Services for Audiobook

Audiobook's Studio turns text into speech by calling a **TTS Service** over HTTP. It does not synthesize anything itself. It speaks two APIs, one at a time:

| | **Audiobook TTS API** (default) | **OpenAI-compatible API** |
| :-- | :-- | :-- |
| Setting | `ttsApi` / `AUDIOBOOK_TTS_API` = `audiobook` | `openai` |
| Voices | listed by the service | added by you in Studio |
| Language of the text | sent with each request | not sent; the voice or the model decides |
| Model | the service decides | `ttsModel` / `AUDIOBOOK_TTS_MODEL`, required |

Run `audiobook setup` to choose. Studio never guesses, because both APIs use the path `/v1/audio/speech`. A change takes effect at the next start.

## What both APIs have in common

- **Address.** `ttsUrl` / `AUDIOBOOK_TTS_URL`, default `http://127.0.0.1:8000`, with or without a trailing `/v1`. A path before it (`https://example.com/tts`) is kept. If the address is not on your computer or local network, the text of your Books is sent there.
- **Token.** `ttsToken` / `AUDIOBOOK_TTS_TOKEN`, optional, sent as `Authorization: Bearer <token>`. A redirect on the same host name keeps it, also from `http` to `https`; to another host name, or from `https` back to `http`, it is left out.
- **Audio.** A WAV file with **mono, 16-bit, integer PCM** samples. Any sample rate, but the same one for every request. MP3, Ogg, FLAC, float samples and stereo are refused.
- **Text.** At most 300 characters (Unicode code points) in a request. Narration sends one request at a time; a preview or a check may arrive while one is running.
- **Speed.** A number from 0.5 to 1.5, where 1 is normal.
- **Waiting.** A request may take up to 180 seconds. After a network error, a 429 or a 5xx status Studio tries twice more, after 1 and 4 seconds (a `Retry-After` header is not read). Another 4xx status is not tried again. When a passage fails for good, its Chapter fails and narration goes on with the next one.
- **Errors.** Studio shows the message of a JSON error, shortened to 512 bytes and without your token or the text of the Book. It reads `{"error": "..."}`, `{"error": {"message": "..."}}`, `{"message": "..."}` and `{"detail": "..."}`.
- **Sanity check.** While narrating, and in `audiobook tts check`, audio shorter than 15 ms per character of text, whatever the speed, is treated as a failure.

- **Answering while busy.** `GET /health` (Audiobook TTS API) or `GET /v1/models` (OpenAI-compatible) must answer while a passage is being synthesized: within 5 seconds, or narration does not start, and within 10 seconds, or Studio shows the service as not reachable. A server that handles one request at a time fails this during long passages.

## The Audiobook TTS API

Write a service with these four routes and Studio can use it.

**For all routes:** the paths are under the address as given: with `ttsUrl` = `https://example.com/tts`, liveness is `https://example.com/tts/health`. Requests with a body are JSON and carry `Content-Length`. Ignore fields you do not know, in requests and in answers. Anything added to this API later is optional.

The examples use:

```sh
TTS=http://127.0.0.1:8000
TOKEN=change-me
```

### `POST /v1/audio/speech` (required)

Synthesizes one passage.

```sh
curl -sS "$TTS/v1/audio/speech" \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"text":"Hello, this is a test.","lang":"en","voice":"low","speed":1}' \
  -o out.wav
```

| Field | Type | Meaning |
| :-- | :-- | :-- |
| `text` | string | The passage. Never empty in a real request |
| `lang` | string | `vi` or `en` |
| `voice` | string | The `id` of a listed voice. Studio's narration always sends one; a service should use a default when it is missing |
| `speed` | number | 0.5 to 1.5. Always sent |

**Answer:** status 200 with the WAV as the body. Two headers are optional: `X-Audio-Sample-Rate` (in Hz) and `X-Audio-Duration-Seconds`.

**Errors:**

| Status | When |
| :-- | :-- |
| 400 or 422 | The request is incomplete or wrong: empty text, unknown voice |
| 401 or 403 | The token is missing or wrong |
| 429, 503 or another 5xx | Busy, not ready or failed; Studio tries again |

**The empty request.** A request with the body `{}` must be answered with **400 or 422, and nothing may be synthesized**. Studio's setup and `audiobook tts check` send it, with the token, to find out whether the token is accepted. Check the token before the body, so that a wrong token gets 401 or 403.

```sh
curl -sS -o /dev/null -w '%{http_code}\n' "$TTS/v1/audio/speech" \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d '{}'
# 400 or 422
```

### `GET /v1/voices?lang=` (required)

Lists the voices that can speak `lang` (`vi` or `en`). Studio asks for it without a token, so it must be public.

```sh
curl -sS "$TTS/v1/voices?lang=en"
```

```json
{
  "voices": [
    {
      "id": "low",
      "display_name": "Low tone",
      "gender": "female",
      "languages": ["vi", "en"],
      "region": { "en": "uk" },
      "speaking_rate": { "en": 2.5 }
    }
  ],
  "default_voices": { "vi": "low", "en": "low" }
}
```

Only `voices` and the `id` of each voice are required. Give `languages` too unless every voice speaks every language.

| Field | Meaning |
| :-- | :-- |
| `id` | What Studio saves with a Book and sends as `voice`. Any string, with no structure Studio relies on. Keep it stable: cached audio is found by it |
| `display_name` | The name to show instead of the `id` |
| `name` | The name to show when there is no `display_name` |
| `gender` | `female` or `male`, used for a filter |
| `description` | A short line shown with the voice |
| `languages` | What the voice speaks, `vi`, `en` or both. A voice without it is assumed to speak every language |
| `region` | Accent per language: `north`, `central` or `south` for `vi`, `us` or `uk` for `en`. Other words are shown as they are |
| `speaking_rate` | Pace per language: syllables per second for `vi`, words per second for `en` |
| `source` | `service` or `bundle` marks your own voices, listed apart from the others. Any other value counts as built in |
| `default_voices` | Beside `voices`: the voice to mark as default for each language |

A Book whose saved voice is not listed for its language is shown with that voice as **Not available now**, and the author is asked to choose another one. Studio never takes another voice in its place.

**Voice ids of Vocadock.** Its ids are `<engine>:<voice>` (`vieneu:Hải Đăng`, `phonon:Harper`), and it refuses an id without the engine. A Book saved with a VieNeu voice by its bare name (`Hải Đăng`) therefore needs the voice chosen again. When `vieneu:Hải Đăng` is chosen, audio and cached passages made as `Hải Đăng` still count as that voice, so nothing is narrated again. This rule applies to `vieneu:` only, and only with the Audiobook TTS API.

### `GET /health` (required)

Says that the service is running. It must be public and answer 200. The body is not read.

```sh
curl -sS "$TTS/health"
```

### `GET /v1/info` (optional)

Names the engine and the model, or lists the engines. Only `audiobook tts check` reads it, and it sends the token.

```sh
curl -sS -H "Authorization: Bearer $TOKEN" "$TTS/v1/info"
```

```json
{ "engine": "tone-service", "model": "sine" }
```

A service with more than one engine lists them instead. `audiobook tts check` prints the `id`, `model` and `state` of each; all three are optional.

```json
{
  "engines": [
    { "id": "vieneu", "model": "v3turbo", "state": "loaded" },
    { "id": "phonon", "model": "phonon", "state": "idle" }
  ]
}
```

### An example service

[`examples/tone-service`](../examples/tone-service/main.go) is a complete service in one file of Go, using only the standard library. It answers with a tone instead of speech.

```sh
TTS_TOKEN=change-me go run ./examples/tone-service -addr 127.0.0.1:8000
```

## Check a service

```sh
audiobook tts check
audiobook tts check --url http://127.0.0.1:8000 --api openai --model my-model --voice my-voice --lang en
```

It uses the saved settings, or what the options give. With the Audiobook TTS API it asks for the voices of `vi` and `en` and synthesizes with the default voice of each, or else the first listed; a language without voices is `missing`, unless you asked for it with `--lang`. There is no option for the token: it comes from `AUDIOBOOK_TTS_TOKEN` or the settings file, and a saved token is only sent to the address it was saved with. It prints one line per check (`passed`, `failed` with the reason, or `missing` for something optional), synthesizes one short sentence per language, writes no file and exits with 0 when everything required passed. With the OpenAI-compatible API it needs a voice: `--voice`, or the first one added in Studio.

## OpenAI-compatible services

For servers you run yourself that offer OpenAI's speech route. OpenAI's own paid service is not supported or tested.

### What Studio sends

```sh
curl -sS "$TTS/v1/audio/speech" \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"model":"my-model","input":"Hello, this is a test.","voice":"my-voice","response_format":"wav"}' \
  -o out.wav
```

- `speed` is added only when it is not 1, because some servers refuse it.
- The language of the Book is **not** sent. A model may answer a language it cannot speak with status 200 and audio that is wrong. Studio cannot notice this: listen to the preview, and tick only the languages a voice really speaks.
- The answer must be the WAV described above. The sample rate is read from the file. The lengths in its header are not trusted, since streaming servers write placeholders.
- `GET /v1/models` shows whether the service is there. Any HTTP answer means reachable; 401 or 403 means that the token is refused. A server that leaves this route public cannot say that a token is wrong before the first synthesis.

### Add your voices

There is no standard way to list voices, so you add them. Open the voice list of a Book in Studio and choose **Add a voice**:

- **Voice code** (required): the value the server expects in `voice`, exactly as its own documentation or voice list writes it. Spaces and letters such as `ả` are allowed. At most 100 characters.
- **Languages** (required): Vietnamese, English or both.
- **Display name** and **gender** are optional.

**Preview** plays the voice before you save it. Added voices are kept in `config.json` and are used by all Books. Removing one keeps the audio already narrated; a Book that used it needs another voice before the next narration.

Audio is cached per API, model and address, so another server never reuses the audio of a voice with the same code.

### Tried servers

Only servers that were really tried are listed. Both below were called with `curl` and used with Studio: `audiobook tts check`, narration refused without a voice, adding a voice, preview, three narrated Chapters (m4a Parts at the server's sample rate, 24 and 48 kHz) and EPUB export worked, and no key appeared in the log or the settings. Ollama was tried with a short English Book, VieNeu-TTS with a short Vietnamese one. With each of the two, a narrated Book was also published to a Hosting on the same machine and listed there (by hand, on a Mac, 2026-12-23).

| Server, version | Tried on | Model and voice | What does not work |
| :-- | :-- | :-- | :-- |
| [Ollama](https://ollama.com) 0.40.22 | 2026-12-23 | `phonon` (English only), `Freya` | A `speed` other than 1 is refused with 400: a preview at 1.2 shows "only speed 1 is supported". Vietnamese text is answered with status 200 and audio, not an error |
| [VieNeu-TTS](https://github.com/pnnbao97/VieNeu-TTS), `python -m apps.openai_speech`, source of 2026-12-20, package `vieneu` 3.8.7 | 2026-12-23 | `vieneu-v3-turbo`, `Hải Đăng` (Vietnamese and English) | `speed` is accepted and ignored, so the speed of a Book has no effect. The only sign is the response header `x-vieneu-ignored: speed` |

Details:

- **Ollama:** the WAV is 24 kHz mono 16-bit, sent chunked with placeholder lengths. `GET /v1/models` lists all models, speech or not. An unknown voice is refused with 400 and a message that lists every voice, so Studio shows only its beginning. The first request after a pause took 5.3 s, the next one 0.15 s.
- **VieNeu-TTS:** the WAV is 48 kHz mono 16-bit with placeholder lengths. `GET /v1/models` answers 401 without the key. A wrong key (401) and an unknown voice (400) are answered in OpenAI's error form. According to its documentation (not tried) it serves one request at a time on a CPU and answers 429 with `Retry-After` when its queue is full; Studio tries twice more, and if the queue is still full the Chapter fails.

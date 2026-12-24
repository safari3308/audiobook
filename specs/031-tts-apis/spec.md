# Spec 031: Two TTS APIs, and a Repository Others Can Use

Studio, documentation and repository. Follows ADR-0012. Needs spec 026 for the settings file and the setup questions; built right after it.

## Why

The repository is going to be public. Studio narrates only through the author's own TTS service, whose code stays private, so nobody else could narrate a Book. Two things solve that: a written description of the API Studio uses, so that others can build a service for it, and support for the OpenAI speech API, which several free TTS projects already offer.

## Behaviour

### A. Two APIs, one at a time

| | **Audiobook TTS API** (default) | **OpenAI-compatible API** |
| :-- | :-- | :-- |
| Setting `ttsApi` / `AUDIOBOOK_TTS_API` | `audiobook` | `openai` |
| Voices | listed by the service, with language, gender, region and pace | added by the author in Studio |
| Language of the text | sent with each request | not sent; the voice or the model decides |
| Model | the service decides | setting `ttsModel` / `AUDIOBOOK_TTS_MODEL`, required |

- Studio uses one TTS Service. An installation without `ttsApi` behaves exactly as before this spec, and its cached passages stay valid.
- Studio never guesses the API: both use the path `/v1/audio/speech`, so a guess could be wrong without an error.
- The address may be given with or without a trailing `/v1`, because OpenAI clients are usually configured with it.
- OpenAI's own paid service is not supported or tested. The documentation names servers people run themselves.

### B. Setup

- After the address, `audiobook setup` and the first run ask which API the service speaks; Enter keeps the Audiobook TTS API. For the other one a second question asks for the model. The number of questions for someone who presses Enter grows by one.
- With the OpenAI-compatible API, setup can only check that the address answers, and whether the token is refused where the server says so. It then says that voices are added in Studio.
- When the address is not on this computer or the local network, setup says that the text of the Books is sent there.

### C. Voices for the OpenAI-compatible API

- The voice list of a Book has **Add a voice**: voice code and language (Vietnamese, English or both) are required, display name and gender are optional. **Preview** works before saving, with the values in the form.
- An added voice can be edited and removed. The code cannot be edited, because Books refer to it. Removing one that Books use asks first and names how many; those Books keep their audio and their voice code, and need a new voice before the next narration.
- Added voices are saved in `config.json`, in the order they were added, and are used for all Books. Codes are unique, at most 100 characters, without control characters.
- Studio does not read a voice list from an OpenAI-compatible server: there is no standard for it.
- An empty list explains what a voice code is and links to the documentation. A Book without a voice cannot be narrated with this API, and the reason is shown.
- With the Audiobook TTS API there is no **Add a voice**, and voices added earlier stay in the settings, unused.

### D. Requests to an OpenAI-compatible server

- `POST /v1/audio/speech` with `model`, `input`, `voice` and `response_format: "wav"`. `speed` is sent only when it is not 1, because some servers refuse it.
- The answer must be a mono 16-bit PCM WAV; the sample rate is read from the file. The length in the header is not trusted, since streaming servers write a placeholder. Any other format fails with a sentence that names what came and what is needed.
- No liveness route is assumed. Any HTTP answer to `GET /v1/models` means reachable; 401 and 403 mean that the token is refused.
- Retries, timeouts, the 300-character limit and the Console work as for the first API. The message of a JSON error is shown as today: shortened, and without the text of the Book or the token.
- The API, the model and the address are part of the key of a cached passage, so another engine never reuses the audio of a voice with the same code.

### E. Changing the API

- It is changed with `audiobook setup` and takes effect at the next start.
- Narrated Chapters stay as they are. A Book whose voice the current service does not offer shows that, and asks for a voice before the next narration.

### F. `audiobook tts check`

- Checks a TTS Service without Studio, with the saved settings or with `--url`, `--api`, `--model`, `--voice` and `--lang`. There is no option for a token: it comes from the environment or the settings, and a saved token goes only to the saved address.
- It prints one line per check: passed, failed with the reason, or optional and missing. It synthesizes one short built-in sentence per language and reports the audio format, its length and how long it took. It writes no file.
- Exit code 0 when everything required passes, otherwise 1. It never prints the token.
- With the OpenAI-compatible API it needs a voice: `--voice`, or the first added one.

### G. Documentation

`docs/tts-api.md`, in English, for someone who has never seen this repository:

- **Audiobook TTS API:** each route with a `curl` example, request, answer, errors and what is required.

  | Route | |
  | :-- | :-- |
  | `POST /v1/audio/speech` with `text`, `lang`, `voice`, `speed` | required; answers a WAV |
  | `GET /v1/voices?lang=` | required; only `id` is required per voice, and the rest is explained field by field |
  | `GET /health` | required; public |
  | `GET /v1/info` | optional; name and model |

  An empty request must be refused with 400 or 422 without synthesizing, because setup uses that to check the token. Servers and clients ignore fields they do not know, and later additions are optional. Routes of the author's service that Studio does not use are not mentioned.
- **OpenAI-compatible API:** what Studio sends and accepts (section D), and how to add voices.
- A table of servers that were really tried, with version, date, voice code used and what does not work. At least one can speak Vietnamese. Servers that were not tried are not listed as working.
- A small example service for the Audiobook TTS API that answers with a tone, runnable with the standard library of Go or Python. It is also used by a test, so it cannot go out of date.

### H. The repository

- Current files no longer name the author's private service, link to it or contain the author's real host names. The text says "TTS Service", and examples use `example.com`. This covers the interface in both languages, comments, scripts, specs, ADRs and `deploy/`.
- The README starts with what a stranger needs: what it does, what it needs (`ffmpeg`, a TTS Service), how to get a service for Vietnamese and for English, and how to run it.
- `LICENSE` is MIT. Licences of the Go and npm packages in the binary, and of bundled data, are checked for a conflict and their notices are included as they require.
- Old commits and pull requests stay as they are. They contain names but no code of the private service.

### I. Making it public

The author decides this in a separate step, after H is merged. Before it: search the whole history, the pull requests and the issues for secrets; set `CI_LOCAL` to `false` and take the local runner off the repository, so that no code of strangers runs on the author's computer; require approval for workflows from forks.

Done on 2026-12-24. The search found no secret in the history, pull requests, issues and CI logs. CI runs on GitHub's runners and builds the Hosting image after each merge to `main`.

## Out of scope

Several TTS Services at once or one per Book, a voice list from OpenAI-compatible servers, other formats than WAV, streaming, voice cloning, `instructions` and other fields of single servers, changing the API while Studio runs, OpenAI's Realtime API, changes to the author's TTS service, a contribution guide.

## Acceptance

- A Book is narrated, exported and published with an OpenAI-compatible server that runs on the author's Mac, in English and in Vietnamese.
- With settings from before this spec, requests to the TTS Service are byte for byte the same, and a narrated Book is narrated again completely from the cache.
- Two services with the same voice code never share cached audio.
- Tests with a fake server: a WAV with a placeholder length, 24 kHz, stereo, float, MP3, an empty answer, HTML with status 200, 400 for `speed`, 401, 429, 503, and no `/v1/models`.
- Adding, editing, previewing and removing a voice work by keyboard, in English and Vietnamese. A second Studio setting written at the same time is not lost.
- The example service passes `audiobook tts check` and can narrate a Book.
- Secret test: the token is in no output of `tts check`, log, Console entry, error or API answer, also when a server repeats it in an error.
- Someone who reads only `docs/tts-api.md` can write a service that passes the check. A fresh agent without access to the client code does this as a test.
- A search of the current files for the private service's name and the real host names finds nothing.

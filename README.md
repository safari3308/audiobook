# Audiobook

Turn your ebooks into audiobooks on your own computer, then read and listen on your phone.

Audiobook is two programs built from one repository and sharing one web interface:

- **Studio** (`audiobook`, on your computer): import an EPUB, PDF, TXT or Markdown file, fix its chapters, narrate it, export it as EPUB, and publish it.
- **Hosting** (`audiobook-hosting`, optional, on a server): a mobile-first web app (PWA) where listeners read and play the published books, offline too, each with their own progress. Sign-in is OpenID Connect (tested with Zitadel).

The interface is in English and Vietnamese. Audiobook contains no speech engine: the speech comes from a **TTS Service** that you run.

## What you need

| | For | |
| :-- | :-- | :-- |
| Go 1.26 or newer, Node.js 24, pnpm, `make` | building | The pnpm version is named in [web/package.json](web/package.json) |
| `ffmpeg` and `ffprobe` on `PATH` | narrating | On macOS: `brew install ffmpeg` |
| A TTS Service | narrating | See below; free ones run on your own computer |
| A server with a TLS reverse proxy | Hosting only | See [deploy/DEPLOY.md](deploy/DEPLOY.md) |

It is developed and used on macOS; CI also tests it on Linux. Windows is not tried.

## Get a TTS Service

Studio speaks two APIs, described in [docs/tts-api.md](docs/tts-api.md): the OpenAI speech API, which several free TTS servers offer, and its own small Audiobook TTS API. The two servers below were tried with Studio; [their limits](docs/tts-api.md#tried-servers) are listed there.

### Vietnamese (and English): VieNeu-TTS

[VieNeu-TTS](https://github.com/pnnbao97/VieNeu-TTS) is a separate open-source project. Its README gives these steps (on macOS or a machine without a GPU; with an NVIDIA GPU use `uv sync --extra cuda`). It needs [uv](https://docs.astral.sh/uv/):

```bash
git clone https://github.com/pnnbao97/VieNeu-TTS.git
cd VieNeu-TTS
uv sync
uv run python -m apps.openai_speech      # serves http://127.0.0.1:8000
```

The server is open unless you set `VIENEU_API_KEY` for it; then give the same value to Studio as the token.

| Studio setting | Value |
| :-- | :-- |
| TTS service address | `http://127.0.0.1:8000` |
| API | `openai` |
| Model | `vieneu-v3-turbo` |
| Token | the value of `VIENEU_API_KEY`, or empty |
| Voice code to add in Studio | `Hải Đăng` (Vietnamese and English); `GET /v1/voices` lists the others |

The speed of a Book has no effect with this server.

### English: Ollama

[Ollama](https://ollama.com) 0.40.9 or newer has speech models; its library page says they need Apple Silicon. See [its speech guide](https://docs.ollama.com/capabilities/speech).

```bash
ollama pull phonon                       # the Ollama app serves http://127.0.0.1:11434
```

| Studio setting | Value |
| :-- | :-- |
| TTS service address | `http://127.0.0.1:11434` |
| API | `openai` |
| Model | `phonon` |
| Token | empty |
| Voice code to add in Studio | `Freya` (English only) |

It accepts only speed 1. Ollama's library page gives the default `phonon` model the Apache 2.0 licence, and the larger 40M tags a non-commercial one.

### Your own

Write a service for the Audiobook TTS API; [`examples/tone-service`](examples/tone-service/main.go) shows all of it in one file of Go, with a tone instead of speech:

```bash
TTS_TOKEN=change-me go run ./examples/tone-service -addr 127.0.0.1:8000
```

## Build and first run

```bash
git clone https://github.com/safari3308/audiobook.git
cd audiobook
make install                    # builds the app and puts it in ~/.local/bin (PREFIX=... changes this)
audiobook setup                 # folder for the Books, address of the TTS Service, API, model, token
audiobook tts check --voice "Hải Đăng" --lang vi     # for Ollama: --voice Freya --lang en
audiobook                       # Studio, http://127.0.0.1:9393 (loopback only)
```

With the Audiobook TTS API, `audiobook tts check` needs no options. Then, in the browser:

1. Import a book.
2. With the OpenAI-compatible API, open the voice list of the Book, choose **Add a voice** and enter the voice code and its languages from the table above.
3. **Preview** the voice, then narrate. Listen in Studio, export an EPUB, or publish to your Hosting.

## Running and settings

```bash
audiobook                       # Studio, http://127.0.0.1:9393 (loopback only)
audiobook setup                 # ask the questions again, without starting Studio
audiobook backup                # all Books in one file (see "Back up and restore")
audiobook restore file.zip      # put the Books of a file back
audiobook-hosting               # Hosting, http://0.0.0.0:8080
```

`make build` writes both `bin/audiobook` and `bin/audiobook-hosting`; `make install` installs `audiobook` (Studio), `make install-hosting` installs `audiobook-hosting` (Hosting); `make run-studio` and `make run-hosting` build and start them.

The legacy `--mode` flag and `AUDIOBOOK_MODE` variable are no longer needed: each binary accepts its own value without effect and refuses the other, naming the right binary. The first start of Studio in a terminal asks for the folder for the Books, the address of the TTS service, the API it speaks (and the model, for `openai`) and its token (Enter accepts the value shown; what you type for the token is not shown), saves them and starts. Later starts ask nothing. Without a terminal it never waits: it uses what it has and the defaults. `audiobook setup` asks again, with the saved values as defaults; type `-` at the token to remove it. A running Studio uses the new values after a restart.

Studio keeps everything in `~/.audiobook`:

```text
~/.audiobook/        only you can open it (0700)
├── config.json      settings and tokens (0600)
└── data/            your Books
```

Back your Books up with `audiobook backup` (below). The leading dot only hides the folder in Finder; it is not a backup. A copy of the whole folder holds your tokens, so keep such a copy private.

**If you started Studio with `--mode studio` before:** the Books are no longer expected in `./data`. Start Studio once from the folder that holds `./data` (usually the source checkout). On the first run it copies the Books to the chosen folder, compares every file, and leaves `./data` unchanged; stop any running Studio first. If the settings were saved somewhere else first, nothing is copied later; Studio then says so when its folder is empty, and `audiobook setup` can point at the old folder instead. Started without a terminal and with no `config.json`, Studio goes on using `./data` and recommends `audiobook setup` (run that from the same folder). Variables such as `AUDIOBOOK_TTS_TOKEN` keep working and can be saved when the app asks; after that you no longer need to load them.

Each setting comes from the first of: flag, environment, `config.json`, default.

| Setting | Flag | Environment | Saved | Default (Studio) |
| :-- | :-- | :-- | :-- | :-- |
| Listen address | `--addr` | `AUDIOBOOK_ADDR` | no | `127.0.0.1:9393` |
| Folder for the Books | `--data-dir` | `AUDIOBOOK_DATA_DIR` | `dataDir` | `~/.audiobook/data` |
| TTS service address | | `AUDIOBOOK_TTS_URL` | `ttsUrl` | `http://127.0.0.1:8000` |
| TTS token (secret) | | `AUDIOBOOK_TTS_TOKEN` | `ttsToken` | empty |
| API the TTS service speaks (`audiobook` or `openai`) | | `AUDIOBOOK_TTS_API` | `ttsApi` | `audiobook` |
| Model, for the `openai` API | | `AUDIOBOOK_TTS_MODEL` | `ttsModel` | empty |

A saved token is only sent to the address it was saved with: with another `AUDIOBOOK_TTS_URL` it is left out, and Studio says so. Hosting never reads `config.json` and keeps `./data` as its default (`/data` in its image). Studio refuses a non-loopback address unless `AUDIOBOOK_ALLOW_INSECURE_LAN=true`. For UI work run `cd web && pnpm dev` next to a running Studio (or `VITE_API_TARGET=http://127.0.0.1:8080 pnpm dev` for Hosting).

Unless sign-in is turned on (below), Studio has none, so it answers 403 to a request that does not address it by a loopback name (such as `127.0.0.1` or `localhost`), to its API when the browser says the request comes from another site or port, and to any request that a proxy has added headers to. Only `/healthz` is answered regardless. No page can show Studio in a frame. A tunnel to Studio therefore does not work without sign-in: it connects from this machine, but it carries a public name or proxy headers, and anyone who knew the name could read and change your books. With `AUDIOBOOK_ALLOW_INSECURE_LAN=true`, IP addresses, names without a dot and `.local` names are accepted too.

### Back up and restore

```bash
audiobook backup                          # audiobook-backup-<date>-<time>.zip in the current folder
audiobook backup books.zip --book <id>    # one Book; repeat --book for more
audiobook restore --dry-run books.zip     # what would happen, changing nothing
audiobook restore books.zip
```

Stop Studio first: it locks its data folder, and both commands say so while it runs. A **Backup** holds whole Books: text, Versions, audio, timings, covers, narration records and what Studio knows about the last Publish. It never holds settings or tokens, but it does hold the full text and audio, so keep it private. The **Chunk cache** is left out unless `--with-cache` is given; without it a paused narration narrates its finished passages again, and restore says in its list when replacing a Book drops the cache it has here. A backup never overwrites a file.

A **Restore** checks the whole file, lists every Book with what will happen, and asks once before it starts. It adds a Book that is not there, leaves alone one that is the same, and replaces one that has not changed since the last backup or restore on this computer. In every other case it asks: keep mine (the default) or replace. Without a terminal such Books are kept and the command ends with an error. A replaced Book is moved to `replaced/` in the data folder (`~/.audiobook/data/replaced/`); Studio does not show it, and the output names the place. The latest copy of a Book is `replaced/<id>`, which the next restore of that Book overwrites. A copy with changes that are in no Backup is kept as `replaced/<id>-<date>-<time>` instead and is never removed: delete these yourself when you no longer need them. Books that are not in the file stay as they are, and nothing is merged inside a Book.

### Work on two computers

To move from computer A to computer B:

1. Stop Studio on A.
2. On A: `audiobook backup books.zip`.
3. Copy `books.zip` to B.
4. On B, with Studio stopped: `audiobook restore books.zip`.

The way back is the same, with A and B swapped. Edit on one computer at a time: when a Book was changed on both, one of the two versions has to be chosen, and the other one's changes are not merged in. Hosting shows whichever was published last. Both computers need a version of `audiobook` that has these commands.

### Open Studio from another computer

`audiobook setup` can give Studio a public address behind a tunnel or another proxy that ends TLS ([ADR-0011](docs/adr/0011-remote-studio-behind-sign-in.md)). Studio then asks for sign-in at your identity provider, lets in an **Admin** only, and does so on this machine too. It still listens on loopback only. [deploy/STUDIO-REMOTE.md](deploy/STUDIO-REMOTE.md) walks through it: Zitadel, the Cloudflare tunnel, starting at login on macOS and a TTS Service on a second computer.

| Setting | Environment | Saved |
| :-- | :-- | :-- |
| Public address of Studio (`https`) | `AUDIOBOOK_PUBLIC_URL` | `publicUrl` |
| Issuer | `AUDIOBOOK_OIDC_ISSUER` | `oidcIssuer` |
| Client id and secret (secret) | `AUDIOBOOK_OIDC_CLIENT_ID`, `AUDIOBOOK_OIDC_CLIENT_SECRET` | `oidcClientId`, `oidcClientSecret` |
| Organization id (optional) | `AUDIOBOOK_OIDC_ORG_ID` | `oidcOrgId` |
| Session key (secret, made by setup) | `AUDIOBOOK_SESSION_KEY` | `sessionKey` |
| Admins by email, for a token without roles | `AUDIOBOOK_ADMIN_EMAILS` | `oidcAdminEmails` |

The role claim and the role names (`AUDIOBOOK_OIDC_ROLE_CLAIM`, `..._ADMIN_ROLE`, `..._BASIC_ROLE`) come from the environment only, as on Hosting. With only some of these settings, Studio does not start and names what is missing.

Studio can import EPUB, PDF (text layer only), TXT and Markdown files (up to 100 MB), detect the language, split the text into chapters and sentences, and edit titles, paragraphs and chapter boundaries. Books are stored as folders under `<data-dir>/books/` (see [ADR-0002](docs/adr/0002-filesystem-book-package.md)). TXT files must be UTF-8.

Studio narrates books through the TTS Service: pick a voice, preview it, and narrate; each chapter becomes AAC m4a Parts of about 5-8 minutes with per-sentence timing. It needs `ffmpeg` on `PATH`, and the settings of the service (see above). `audiobook tts check` tests a service without starting Studio and shows how long each sentence took.

Studio publishes a book to Hosting over HTTP, as soon as one chapter of its text has audio. Chapters that still wait for audio are published as text and marked **Audio later**; publish again when more are narrated. Audio that no longer matches its text is never published, and Studio asks before listeners lose audio they already have. Only new or changed files are uploaded, Studio asks before it replaces what it did not publish last, and a book can be unpublished (deleting it in Studio never touches Hosting).

| Variable | Where | Meaning |
| :-- | :-- | :-- |
| `AUDIOBOOK_PUBLISH_URL` | Studio | Hosting base URL. Must be `https`; plain `http` only for localhost |
| `AUDIOBOOK_PUBLISH_TOKEN` | Studio and Hosting | Shared bearer token (secret; never logged). Optional: a Studio can be [connected with a code](#connect-a-studio-with-a-code) instead. Hosting without it accepts only those Studios |

### Connect a Studio with a code

Instead of copying a shared token, an **Admin** can pair each Studio with Hosting ([ADR-0010](docs/adr/0010-pair-studio-with-admin-issued-code.md)). On Hosting, open **Settings**, then **Admin**, and press **Connect a Studio**: a code such as `ABCD-EFGH` appears. It works once, for 5 minutes, and the fifth wrong try cancels it. In Studio, open a Book, then **Publish**, and enter the address of Hosting (for example `https://books.example.com`), the code and a name for the computer. Publishing works at once.

Studio saves the address and its own **Studio Token** in `config.json` (`publishUrl`, `publishToken`). The token is sent only to that address, lasts 90 days from its last use, and allows what the shared token allows: publish, replace, list and unpublish every Book. **Disconnect** in the Publish panel gives it up; the Admin page lists the connected Studios and revokes each one on its own. Hosting keeps only a digest of each token in `app.db`; if that database is lost, pair again.

Pairing needs a newer Hosting, so update Hosting before Studio. The variables above keep working and win over the saved settings: with `AUDIOBOOK_PUBLISH_TOKEN` set in Studio there is nothing to pair, and with only `AUDIOBOOK_PUBLISH_URL` set the address in the form is fixed. Pairing makes the shared token optional: after pairing, remove `AUDIOBOOK_PUBLISH_TOKEN` from Hosting and restart it, and only paired Studios can publish. Removing a person's Admin role does not revoke the Studios they connected.

Hosting stores published books under `<data-dir>/library/` by default. Run it behind a TLS reverse proxy.

Hosting can keep the Library in S3-compatible object storage instead (tested on Oracle Cloud Always Free); see [ADR-0005](docs/adr/0005-pluggable-storage-content-addressed-s3.md). Studio then uploads straight to the bucket with presigned URLs.

| Variable | Meaning |
| :-- | :-- |
| `AUDIOBOOK_STORAGE` | `fs` (default) or `s3` |
| `AUDIOBOOK_S3_ENDPOINT` | host only, for example `<namespace>.compat.objectstorage.<region>.oraclecloud.com` |
| `AUDIOBOOK_S3_REGION`, `AUDIOBOOK_S3_BUCKET` | signing region and bucket (keep the bucket private) |
| `AUDIOBOOK_S3_ACCESS_KEY`, `AUDIOBOOK_S3_SECRET_KEY` | credentials (secret; never logged) |
| `AUDIOBOOK_S3_REQUEST_WARN` | warn when a day's requests pass this number (0 = off) |

Move the Library between backends with `audiobook-hosting storage migrate --from fs --to s3` (or the reverse). `GET /api/hosting/status` shows the backend and today's request count. `go run ./scripts/s3spike -env <file> -endpoint <host> -origin <address of Hosting>` (for Oracle, `-namespace <ns>` in place of `-endpoint`) checks that a bucket does what the s3 backend needs; the env file has `S3_ACCESS_KEY`, `S3_SECRET_KEY`, `S3_REGION` and `S3_BUCKET`.

Hosting serves the reader and player as an installable PWA. Listeners sign in through OpenID Connect (Zitadel); without it the Library routes answer 401 "sign-in is not set up yet". To try the reader on your own machine run Hosting on a loopback address with `AUDIOBOOK_DEV_NO_AUTH=true`; the server refuses that flag on any other address and Studio refuses it outright.

| Variable | Meaning |
| :-- | :-- |
| `AUDIOBOOK_OIDC_ISSUER` | Issuer URL (https). Setting it turns sign-in on |
| `AUDIOBOOK_OIDC_CLIENT_ID`, `AUDIOBOOK_OIDC_CLIENT_SECRET` | Client credentials (secret; never logged) |
| `AUDIOBOOK_PUBLIC_URL` | Address Listeners use, for example `https://books.example.com`; the redirect URI is `<url>/auth/callback` |
| `AUDIOBOOK_SESSION_KEY` | At least 32 characters, signs cookies (secret) |
| `AUDIOBOOK_OIDC_ROLE_CLAIM` | Role claim, default `urn:zitadel:iam:org:project:roles` |
| `AUDIOBOOK_OIDC_ADMIN_ROLE`, `AUDIOBOOK_OIDC_BASIC_ROLE` | Role names, defaults `admin` and `listener` |
| `AUDIOBOOK_OIDC_ORG_ID` | Zitadel organization id. Only users of that organization may sign in: the login is asked to stay inside it and a token owned by another organization is refused, even when an email list matches |
| `AUDIOBOOK_ADMIN_EMAILS`, `AUDIOBOOK_ALLOWED_EMAILS` | Used only when the token has no role claim |

Access is denied unless a role or a listed verified email grants it. See [spec 007](specs/007-oidc-progress/spec.md). Chapters can be downloaded per device for offline listening (Downloads tab).

Hosting keeps each Listener's Progress in `<data-dir>/app.db` (SQLite). Back that file up with the rest of the data directory. Players save every 15 seconds and on every action, ask before overwriting a newer place from another device, and offer to resume where you last touched the app. Sleep Timer and an Unattended Cap (default 60 minutes) pause audio by themselves.

Select words in the reader and choose "Look up" for their definition. Hosting asks dictionaryapi.dev (English) or English Wiktionary (Vietnamese) for the words, and nothing else, and caches answers in `<data-dir>/dictionary.db`; the Listener's browser never contacts those sites.

To run Hosting in a container (arm64 image, Compose, Cloudflare tunnel, Zitadel, object storage, backups) follow [deploy/DEPLOY.md](deploy/DEPLOY.md).

See [GLOSSARY.md](GLOSSARY.md) for the vocabulary, [docs/adr](docs/adr) for decisions and [docs/roadmap.md](docs/roadmap.md) for the build order.

## Licence

[MIT](LICENSE). The licences of the libraries that are part of the program and its web app are in [third-party-notices.txt](web/public/third-party-notices.txt). The file is part of the binary, at `/third-party-notices.txt`; `make notices` refreshes it.

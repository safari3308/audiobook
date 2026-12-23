# Audiobook

Turn ebooks into audiobooks with [vieneu-tts-service](https://github.com/safari3308/vieneu-tts-service), then read and listen on your phone.

One Go + React binary runs in two modes:

- **Studio** (on a Mac with the TTS service): import a book, fix its chapters, narrate it, and publish it.
- **Hosting** (on a small self-hosted server): a mobile-first PWA to browse, read and play published books, with per-listener progress behind OIDC (Zitadel).

## Run it

```bash
make build                      # builds the web app, then bin/audiobook
./bin/audiobook --mode studio   # http://127.0.0.1:9393 (loopback only)
./bin/audiobook --mode hosting  # http://0.0.0.0:8080
```

Settings come from flags or environment: `--mode`/`AUDIOBOOK_MODE` (required), `--addr`/`AUDIOBOOK_ADDR`, `--data-dir`/`AUDIOBOOK_DATA_DIR`. Studio refuses a non-loopback address unless `AUDIOBOOK_ALLOW_INSECURE_LAN=true`. For UI work run `cd web && pnpm dev` next to a running Studio (or `VITE_API_TARGET=http://127.0.0.1:8080 pnpm dev` for Hosting).

Studio has no sign-in, so it answers 403 to a request that does not address it by a loopback name (such as `127.0.0.1` or `localhost`), to its API when the browser says the request comes from another site or port, and to any request that a proxy has added headers to. Only `/healthz` is answered regardless. No page can show Studio in a frame. A tunnel to Studio therefore does not work: it connects from this machine, but it carries a public name or proxy headers, and without sign-in anyone who knew the name could read and change your books. With `AUDIOBOOK_ALLOW_INSECURE_LAN=true`, IP addresses, names without a dot and `.local` names are accepted too.

Studio can import EPUB, PDF (text layer only), TXT and Markdown files (up to 100 MB), detect the language, split the text into chapters and sentences, and edit titles, paragraphs and chapter boundaries. Books are stored as folders under `<data-dir>/books/` (see [ADR-0002](docs/adr/0002-filesystem-book-package.md)). TXT files must be UTF-8.

Studio also narrates books through [vieneu-tts-service](../vieneu-tts-service): pick a voice, preview it, and narrate; each chapter becomes AAC m4a Parts of about 5-8 minutes with per-sentence timing. It needs `ffmpeg` on `PATH` and these settings:

| Variable | Default | Meaning |
| :-- | :-- | :-- |
| `AUDIOBOOK_TTS_URL` | `http://127.0.0.1:8000` | TTS service base URL |
| `AUDIOBOOK_TTS_TOKEN` | empty | Bearer token for the TTS service (secret; never logged) |

`scripts/measure-rtf.sh` measures how fast your TTS service is (audio seconds per second).

Studio publishes a narrated book to Hosting over HTTP. Only new or changed files are uploaded, replacing a published book asks for confirmation, and a book can be unpublished (deleting it in Studio never touches Hosting).

| Variable | Where | Meaning |
| :-- | :-- | :-- |
| `AUDIOBOOK_PUBLISH_URL` | Studio | Hosting base URL. Must be `https`; plain `http` only for localhost |
| `AUDIOBOOK_PUBLISH_TOKEN` | Studio and Hosting | Shared bearer token (secret; never logged). Hosting without it has publishing switched off |

Hosting stores published books under `<data-dir>/library/` by default. Run it behind a TLS reverse proxy.

Hosting can keep the Library in S3-compatible object storage instead (tested on Oracle Cloud Always Free); see [ADR-0005](docs/adr/0005-pluggable-storage-content-addressed-s3.md). Studio then uploads straight to the bucket with presigned URLs.

| Variable | Meaning |
| :-- | :-- |
| `AUDIOBOOK_STORAGE` | `fs` (default) or `s3` |
| `AUDIOBOOK_S3_ENDPOINT` | host only, for example `<namespace>.compat.objectstorage.<region>.oraclecloud.com` |
| `AUDIOBOOK_S3_REGION`, `AUDIOBOOK_S3_BUCKET` | signing region and bucket (keep the bucket private) |
| `AUDIOBOOK_S3_ACCESS_KEY`, `AUDIOBOOK_S3_SECRET_KEY` | credentials (secret; never logged) |
| `AUDIOBOOK_S3_REQUEST_WARN` | warn when a day's requests pass this number (0 = off) |

Move the Library between backends with `audiobook storage migrate --from fs --to s3` (or the reverse). `GET /api/hosting/status` shows the backend and today's request count. `go run ./scripts/s3spike -env <file> -namespace <ns>` checks that a bucket supports what the s3 backend needs.

Hosting serves the reader and player as an installable PWA. Listeners sign in through OpenID Connect (Zitadel); without it the Library routes answer 401 "sign-in is not set up yet". To try the reader on your own machine run Hosting on a loopback address with `AUDIOBOOK_DEV_NO_AUTH=true`; the server refuses that flag on any other address or in Studio mode.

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

Turn on "Look up words" in the reader and tap a word for its definition. Hosting asks dictionaryapi.dev (English) or English Wiktionary (Vietnamese) for the word, and nothing else, and caches answers in `<data-dir>/dictionary.db`; the Listener's browser never contacts those sites.

To run Hosting in a container (arm64 image, Compose, Cloudflare tunnel, Zitadel, object storage, backups) follow [deploy/DEPLOY.md](deploy/DEPLOY.md).

Status: slice 8 (dictionary lookup). See [GLOSSARY.md](GLOSSARY.md) for the vocabulary, [docs/adr](docs/adr) for decisions and [docs/roadmap.md](docs/roadmap.md) for the build order.

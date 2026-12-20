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

Studio can import EPUB, TXT and Markdown files (up to 100 MB), detect the language, split the text into chapters and sentences, and edit titles, paragraphs and chapter boundaries. Books are stored as folders under `<data-dir>/books/` (see [ADR-0002](docs/adr/0002-filesystem-book-package.md)). TXT files must be UTF-8.

Studio also narrates books through [vieneu-tts-service](../vieneu-tts-service): pick a voice, preview it, and narrate; each chapter becomes AAC m4a Parts of about 5-8 minutes with per-sentence timing. It needs `ffmpeg` on `PATH` and these settings:

| Variable | Default | Meaning |
| :-- | :-- | :-- |
| `AUDIOBOOK_TTS_URL` | `http://127.0.0.1:8000` | TTS service base URL |
| `AUDIOBOOK_TTS_TOKEN` | empty | Bearer token for the TTS service (secret; never logged) |

`scripts/measure-rtf.sh` measures how fast your TTS service is (audio seconds per second).

Status: slice 3 (narration pipeline). See [GLOSSARY.md](GLOSSARY.md) for the vocabulary, [docs/adr](docs/adr) for decisions and [docs/roadmap.md](docs/roadmap.md) for the build order.

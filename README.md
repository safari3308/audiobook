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

Status: skeleton (slice 1). See [GLOSSARY.md](GLOSSARY.md) for the vocabulary, [docs/adr](docs/adr) for decisions and [docs/roadmap.md](docs/roadmap.md) for the build order.

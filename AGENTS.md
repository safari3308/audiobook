# Audiobook - Agent Guide

Go + React app that turns ebooks into audiobooks (Studio) and serves them to phones (Hosting). Sibling of `go-dubber`, `vieneu-voice-trainer` and `vieneu-tts-service` in `tts-wksp/`; each is its own Git repository.

- Read first: `.specify/memory/constitution.md`, `GLOSSARY.md`, `docs/adr/`, `docs/roadmap.md`, then the slice's `specs/<NNN>-*/`.
- Language: English only in code, docs, commits, PRs and issues.
- Git: Conventional Commits, branch `<type>/<issue-id>-<summary>` from `main`, PR with `Fixes #<id>`, review before merge.
- Never commit books, audio, databases, `bin/`, `dist/`, `config.json`, `.env`.
- Verification: see constitution principle VII. Frontend uses `pnpm`.

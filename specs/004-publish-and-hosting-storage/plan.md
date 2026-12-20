# Plan: Publish API and Hosting Storage

- `internal/library` is shared: Studio uses the types and validators, Hosting uses the Store. Hosting never imports `narrate`, `tts` or ffmpeg code.
- A commit builds `.new-<id>` from staged files (hard links, copy as a fallback) and live files with the same hash, writes `book.json` and `files.json`, then swaps by rename. Startup recovery restores `.old-<id>` when the live folder is missing.
- Studio change detection uses a cheap digest (manifest plus size and mtime of each file) kept in `publish.json`; hashing happens only when publishing.
- Publish state lives in `publish.json` inside the Book folder rather than SQLite: the data is one small record per Book, and ADR-0002 already makes the folder the unit of storage. SQLite arrives with Progress in slice 6.
- Security: token compared by SHA-256 digests with `subtle.ConstantTimeCompare`; token and URL credentials never appear in logs, errors or API answers; the UI shows the target host only.

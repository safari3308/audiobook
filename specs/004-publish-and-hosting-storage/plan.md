# Plan: Publish API and Hosting Storage

- `internal/library` is shared: Studio uses the types and validators, Hosting uses the Store. Hosting never imports `narrate`, `tts` or ffmpeg code.
- A commit builds `.new-<id>` from staged files (hard links, copy as a fallback) and live files with the same hash, writes `book.json` and `files.json`, then swaps by rename. Startup recovery restores `.old-<id>` when the live folder is missing.
- Studio change detection uses a cheap digest (manifest plus size and mtime of each file) kept in `publish.json`; hashing happens only when publishing.
- Publish state lives in `publish.json` inside the Book folder rather than SQLite: the data is one small record per Book, and ADR-0002 already makes the folder the unit of storage. SQLite arrives with Progress in slice 6.
- Long Books: one limit for the commit request and the stored record; staged files are named by their hash so commit does not hash gigabytes. Rejected: remembering hashes in memory by size and modification time (lost on restart, when resuming matters most), only raising the client timeout (the tunnel still cuts the request), splitting plan and commit into pages (more protocol for sizes that fit).
- The filesystem Store keeps parsed Books in memory and trusts an entry while `book.json` is still the same file, so a commit by another process (`storage migrate`) is seen too.
- Security: token compared by SHA-256 digests with `subtle.ConstantTimeCompare`; token and URL credentials never appear in logs, errors or API answers; the UI shows the target host only.

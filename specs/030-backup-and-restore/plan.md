# Plan 030

1. **`internal/disk`.** Lock on a data folder (`flock`, `LockFileEx`), free space (moved from `setup`), folder sync.
2. **`internal/backup` (tests first).** The file format and its checks, writing, reading a hostile file, planning, applying, recovery, the note of the last backup or restore.
3. **Commands.** `audiobook backup` and `audiobook restore`; Studio takes the lock and recovers at its start; `setup` holds the folders it copies.
4. README, roadmap, AGENTS.md. Gates, cross-builds, a trial with the built program.

## Decisions

- **The file is a zip** with `backup.json` (versions, Books, digests, the size, SHA-256 and modification time of every file) beside `books/<id>/...`. It can be opened without this program. Restore reads the list and accepts only entries that it names.
- **A Book's digest is over names, sizes and hashes**, without the Chunk cache. No clock is in it. Studio writes nothing when a Book is only opened (a test holds this).
- **Modification times are restored to the nanosecond**, because the publish state of a Book is computed from them.
- **The lock is a file, `studio.lock`, that stays.** Rejected: locking the folder itself (Windows cannot, and a data folder that is the settings folder would block the settings writer) and a file that is created and removed (a crash leaves it).
- **No journal for a restore.** The folder names say which step was reached, so recovery cannot disagree with the disk. Rejected: rolling an interrupted swap forward, which would act on a restore the author may have stopped on purpose.
- **A backup gets its name only after it was read again**, with a hard link so that no file is ever replaced; a rename after a check where the file system has no links.
- **Free space is checked against all Books at once**, since none moves before all are unpacked.

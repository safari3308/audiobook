# Spec 030: Back Up and Restore Books

Studio only. Two commands, no change to the web app. Needs spec 026.

## Why

Studio's Books exist once, on one computer, without a backup. The author sometimes moves them to a second computer and back as a zip made by hand. That can take half-written files from a running Studio, leaves old files behind when unpacked over a folder, and overwrites newer work without a word.

## Behaviour

### A. `audiobook backup [file.zip]`

- Writes all Books to one file, by default `audiobook-backup-<date>-<time>.zip` in the current folder. `--book <id>` limits it to one or more Books. An existing file is never overwritten.
- A Book goes in complete: text, Versions, audio, timings, cover, narration records and what Studio knows about its last Publish. The Chunk cache is left out unless `--with-cache` is given; without it, finished passages of a paused Narration Job are narrated again.
- Settings and tokens are never in the file. The output says so, and that the file holds the full text and audio of the Books. Its permissions are `0600`.
- The file has a list of the Books with a digest of each and the SHA-256 of every file. The command reads the finished file again and compares it before it reports success.

### B. `audiobook restore <file.zip>`

First it checks the whole file, then it lists every Book with what will happen, and asks once before it starts.

| Here | What happens |
| :-- | :-- |
| Not there | added |
| The same | nothing |
| Not changed since the last backup or restore on this computer | replaced |
| Changed since then, or never backed up | asked for this Book: keep mine (default) or replace |

- When the file is older than the last backup or restore on this computer, every replacement is asked for.
- Books that are not in the file stay as they are. Nothing is merged inside a Book: a Book is replaced whole or not at all.
- A replaced Book is moved to `~/.audiobook/data/replaced/`, the latest one per Book, and the output names the place. Studio does not show it.
- Without a terminal, Books that would need a question are kept, listed, and the command ends with an error status.
- `--dry-run` shows the list and changes nothing.

"Changed" compares the digest noted at the last backup or restore with the Book now, not the clocks of two computers. The digest leaves out the Chunk cache.

### C. Safety

- Studio takes a lock on its data folder, and both commands need it. While Studio runs they stop and say so. The lock also stops two Studios on one folder. A lock left by a crash does not block.
- Each Book is unpacked beside its target, checked, and moved into place. After an interruption every Book is either the old or the new one, never a mix.
- Names in the file that leave the target folder, links, unknown file kinds, sizes beyond Studio's limits and a file from a newer Book format are refused before anything changes. Free space is checked first.

### D. Working on two computers

The README has the steps: stop Studio on A, back up, copy, restore on B, and the same way back. It says to edit on one computer at a time: when a Book was changed on both, one of the two versions has to be chosen, and that Hosting shows whichever was published last.

## Out of scope

Sync, merging two versions of a Book, scheduled or incremental backups, encryption, cloud storage, buttons in Studio, Hosting's data (`deploy/backup.sh`).

## Acceptance

- Back up and restore into an empty folder gives byte-identical Books without the cache, and Studio opens them.
- Every row of the table is tested, with the A to B to A path, a Book changed on both sides, and an older file.
- A break at each step of a restore leaves every Book whole; a full disk, a damaged file and a cut-off file change nothing.
- Hostile files: `../`, absolute paths, links, two entries of one name, a very large unpacked size.
- A real library of about 80 MB is backed up in under 30 seconds.
- With known tokens in the settings, none is in the file.

## Added while building

Where the text above was silent or could lose work, the safer reading:

- **A replaced copy that was in no Backup** (the author answered "replace" for a Book with changes made only here, or one that cannot be read) is not overwritten by a later restore: it goes to `replaced/<id>-<yyyymmdd-hhmmss>` and stays until the author deletes it. `replaced/<id>` holds the latest ordinary copy. Between the two renames such a Book waits as `books/.unsaved-<id>`, so that an interrupted restore keeps it too.
- **The Chunk cache** is not carried over from the Book here. The list says before the question what becomes of it.
- **Names inside a Book.** A cover name, Chapter id or audio Part file that Studio would join to a path, and that Studio does not write, makes restore refuse the file and backup leave the Book out.
- **The record of the last backup or restore** does not change before a restore moved its first Book. A restore with nothing to write notes only the Books that are the same, and moves the time forward only when none was kept in spite of a question.
- **Both changed, and backed up in between.** A backs up, B edits and backs up, A had edited and backed up too: by the table A's Book is "not changed since the last backup" and would be replaced without a word. Each Book in the file therefore carries the digests it had at earlier backups and restores, and a Book here is replaced without asking only when its digest is one of them. Otherwise it is asked for. This also recognises an older file without clocks; the rule about the time of the file stays.
- **"Older than the last backup or restore"** compares the time the file was made with the time the last backup was made, or the newest restored file was. The time of the restore itself is not used: it would turn every Book left over by an interrupted restore into a question.
- **A Studio without the lock.** The commands also ask the address Studio listens on (`--addr`, `AUDIOBOOK_ADDR`, default), and stop when a Studio answers. An older Studio on another address is not noticed: stop it.
- **A file system that cannot lock.** Studio starts with a warning, as before this spec; the commands stop.
- **Interrupted restore.** A Book is first moved to `books/.outgoing-<id>`, the new one takes its name, then the old one moves to `replaced/`; the earlier replaced copy is removed only after that. Studio and the next command put it right: a Book whose successor did not arrive goes back, one whose successor is in place goes on to `replaced/`.
- **All or nothing until the first move.** Every Book to be written is unpacked and checked before any Book moves, so a full disk or a damaged file changes nothing. This needs free space for all of them at once. An interruption later leaves some Books new and some old, each whole.
- **What a Book is made of.** Only the kinds of files Studio writes (`.json`, `.m4a`, `.wav`, images), with names of ASCII letters, digits, `.`, `-` and `_`. Backup names any other file and leaves it out; restore refuses a file that has one. Leftovers of interrupted writes and files a file manager adds are left out silently. A link in a Book stops the backup.
- **A damaged Book** (its `book.json` cannot be read) is left out, named, and the backup ends with an error after writing the other Books.

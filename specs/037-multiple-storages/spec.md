# Spec 037: Several Storages

Issue: none. Design: ADR-0014. Builds on specs 004, 005, 027 and 033.

## Goal

The audio of a Book can live in another S3-compatible Storage than its text, for example RustFS on a NAS at home, while Hosting stays on a cloud server. The author chooses where at the first Publish, and an Admin can move it later to free space.

## Requirements

### Configuration

- **FR-1** The existing `AUDIOBOOK_STORAGE` and `AUDIOBOOK_S3_*` describe the Main Storage. A Hosting configured before this spec works unchanged.
- **FR-2** `AUDIOBOOK_AUDIO_STORAGES=nas,other` names further Storages. Each has `AUDIOBOOK_STORAGE_<NAME>_ENDPOINT`, `_REGION`, `_BUCKET`, `_ACCESS_KEY`, `_SECRET_KEY` and optionally `_LIMIT_GB`. Names are 1 to 20 lower-case letters and digits, starting with a letter; `main` is reserved. The Main Storage has `AUDIOBOOK_S3_LIMIT_GB` and `AUDIOBOOK_S3_LABEL`, the name shown to people (default `main`). A limit of 0 or none means no limit; 1 GB is 10^9 bytes.
- **FR-3** Hosting refuses to start when a setting is missing or malformed, when two Storages are the same bucket at the same endpoint, or when further Storages are named while the Main Storage is `fs`. Errors never contain keys.
- **FR-4** Hosting starts when a further Storage is unreachable. It still refuses to start without the Main Storage.

### Publish

- **FR-5** At the first Publish of a Book, Studio lists the Storages with used and free space and whether they can be reached; the Main Storage is selected. An unreachable one, or one whose whole limit is smaller than the Book's audio, cannot be chosen, and the reason is shown; one that seems to have less free space than the Book needs can be chosen, with a warning that Hosting checks before anything is uploaded. With one Storage, Studio shows nothing new.
- **FR-6** A later Publish shows the Audio Storage but offers no choice; new audio goes there.
- **FR-7** Audio goes to the Audio Storage; everything else to the Main Storage. The Book changes for Listeners only at the commit, all at once.
- **FR-8** A plan that does not fit the limit of a Storage is refused before any upload. The message names the Storage, what is needed and what is free. Space other running plans still need counts as used.
- **FR-9** Publishing a Book whose Audio Storage is unreachable or not configured is refused, naming the Storage. The published Book stays as it is.
- **FR-10** Unpublish works while the Audio Storage is unreachable (FR-26).
- **FR-11** An older Studio publishes as before: a new Book goes to the Main Storage, a published one keeps its Audio Storage. A newer Studio works with an older Hosting.

### Listening

- **FR-12** When audio cannot be reached, the player says that the audio cannot be reached right now and that the Book can still be read. Reading, Progress, Bookmarks and downloaded audio go on working. Trying again needs no reload.

### Unpublish

Studio already has Unpublish (spec 004). It can take up to 7 days to free the space of a Book published recently, and an Admin has no way to do it on Hosting.

- **FR-25** An Admin can unpublish a Book on the Admin page of Hosting, without a Studio. There the action is called **Delete**, one per Book; "Unpublish" is Studio's word and does not appear on Hosting. It asks first, names the Book and says that Listeners cannot open it any more, that Progress and Bookmarks are kept, that the Book in Studio is not touched and can be published again, and how much space it frees in which Storage.
- **FR-26** After an unpublish, from either side, the files of the Book are deleted right away in the background, whatever their age, unless another Book or a running publish uses them. What could not be deleted, because a Storage is off or Hosting stopped, is deleted later.
- **FR-27** The next Publish of an unpublished Book counts as its first, so the Audio Storage can be chosen again. Studio notices that a Book was unpublished on Hosting and does not show it as published.
- **FR-28** Studio's question before an Unpublish and Hosting's before a Delete say the same facts, each with its own verb.

### Move Audio

- **FR-13** The Admin page shows each Storage (used, limit, reachable, space to be freed and when) and each Book with its audio size and Audio Storage.
- **FR-14** An Admin chooses one or more Books and a destination. The moves run on Hosting, one Book at a time, in the order asked for. Progress is shown in files and bytes. Space at the destination is checked before each Book.
- **FR-15** Listeners hear the Book from the old place until every file has arrived and its size and MD5 were checked. Then one write of the record switches it. `publishedAt`, Progress and downloads do not change.
- **FR-16** Deleting the old audio starts 24 hours after the switch, whatever its age, unless something else uses it. The time survives a restart.
- **FR-17** After a restart of Hosting a move goes on by itself. When a Storage fails, the move is tried 5 times with growing pauses, then stops with its reason and a Continue button; the next Books in the queue go on. Files that arrived are not copied again.
- **FR-18** Cancel leaves the Book where it was. Its files at the destination are removed by the ordinary cleanup.
- **FR-19** A Book that is queued or moving cannot be published or unpublished; the answer says that its audio is being moved. Moving a Book that is being published is refused.

### Cleanup and safety

- **FR-20** Cleanup of an Audio Storage follows the rules of spec 005 for each bucket. It never runs in a bucket with another Library's id or none, nor while any record could not be read. One unreachable Storage does not stop the cleanup of the others.
- **FR-21** A Book whose Audio Storage is not configured any more can be read, is marked on the Admin page, and plays again when a Storage with that name is configured again. Until then nothing is deleted in any further Storage. A bucket remembers the name it was taken under: configured under another name, or a second time under another address, it is neither used nor cleaned, and the error says which name to configure.
- **FR-22** `audiobook storage migrate` refuses to run while further Storages are configured, and says why. It refuses a source that has Books with an `audioStorage`.

### Operations

- **FR-23** `scripts/s3spike` checks any S3-compatible endpoint for everything Hosting relies on, including a browser's CORS preflight and `response-content-type`.
- **FR-24** `deploy/` describes RustFS on a NAS behind an existing Traefik: private bucket, an access key limited to that bucket, a public name for the S3 API only and never for the console, CORS for Hosting's origin, a DNS record that does not pass through a proxying CDN.

## Not in scope

Moving text to another Main Storage, `fs` together with other Storages, one Book's audio in several Storages, automatic overflow or balancing, mirroring, watching a Storage's health all the time, changing Storages without a restart.

## Acceptance

1. A Hosting with today's `.env` starts and serves its Library unchanged.
2. A Book published to `nas` has no `.m4a` blob in the Main Storage, and plays on a phone on the mobile network.
3. With the NAS off, Hosting restarts, the Book opens and can be read, and the player says why there is no audio.
4. A Book is moved from the Main Storage to `nas` while a phone plays it: playback does not stop. A day later the Main Storage is smaller by its audio.
5. Hosting is restarted in the middle of a move, and the NAS is switched off in the middle of another: both end well, without copying finished files again.
6. A Book published an hour ago to the Main Storage is deleted on Hosting's Admin page: its space is freed without waiting 7 days, Studio offers the choice of a Storage again, and after a publish to `nas` a Listener's old place is still there.
7. Hosting pointed at an empty Main Storage deletes nothing on the NAS.

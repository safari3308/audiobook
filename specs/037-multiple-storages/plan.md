# Plan 037

## Order

PR 1 answers whether RustFS can do what Hosting relies on. Nothing after it starts until the spike passes against the real NAS. Then Hosting (PR 2), Studio and the player (PR 3), Unpublish (PR 4), Move Audio (PR 5). Hosting is deployed before Studio.

## Spike (PR 1)

`scripts/s3spike` gets `-endpoint` (a host; the Oracle host stays the default form) and new checks: a wrong body against a signed `x-amz-checksum-sha256` is refused; ETag equals MD5; Range answers 206; GET honours `response-content-type`; OPTIONS for PUT and GET from `-origin` returns the CORS headers; an unsigned GET is refused; a listing over 1,000 keys pages. RustFS had a fault with signed checksums on multipart uploads (rustfs/rustfs#7678; we use single PUTs) and has a report of missing CORS headers on preflight (rustfs/rustfs#10953). If only CORS fails, Traefik can add the headers; if the checksum is not enforced, stop and decide again, because integrity rests on it (ADR-0005).

`deploy/rustfs/` holds a compose file with a pinned version, Traefik labels and no published port. DEPLOY.md gets a section.

## Storage model (PR 2)

- `config.Storage` keeps the Main Storage and gains `Label`, `Limit` and `Audio []NamedS3`.
- In `internal/library`, a `bucket` type takes over from `S3Store` what belongs to one bucket: `objectAPI`, name, limit, request count, blob listing, delete. `S3Store` has `main` and `audio map[string]*bucket`; a path is audio when `audioRe` matches it.
- `record` gains `audioStorage` and `retired` (`[{storage, until, files}]`, used by PR 5). Both are left out when empty, so records of Books on the Main Storage do not change.
- `library.json` holds a random Library id and the name of the Storage the bucket is (`main` for the Main Storage). It is made in the Main Storage at startup when missing and further Storages are configured, and written to an Audio Storage at the first plan that uses it, if that bucket holds no blobs or already has the id. It is not made again in the Main Storage while a record names an Audio Storage: Hosting then refuses to start until it is restored. A bucket with blobs and no id, another id or another name is refused for publishing and cleanup: records find their audio by the name, so a cleanup under another name would see nothing in use.
- `Plan` and `Commit` gain the wanted Audio Storage; an existing record wins, and a different wish is a conflict. Calls to an Audio Storage time out after 20 seconds. In a listing, which takes page after page, that is the wait for each page, within 5 minutes for a publish and 1 hour for the cleanup. Its listing is made before the `op` lock is taken; `protect` keeps cleanup away meanwhile. `Commit` checks audio in the audio listing and the rest in the main one, then writes the record.
- Limits: used is the sum of the listing, plus the unsent bytes of other unexpired plans. Checked in `Plan`; new errors `ErrStorageFull` and `ErrStorageUnavailable` carry the Storage's shown name and become 507 and 503 with a `code`.
- `Locate` signs with the Audio Storage's client. Signing makes no request, so it works while the NAS is off; a Storage that is not configured gives 503.
- `GC` cleans the buckets beside each other, one cleanup per bucket at a time. The blobs in use are worked out per bucket. No Audio Storage is cleaned while a record names a Storage that is not configured.
- The request count and `/api/hosting/status` stay about the Main Storage. That route is public, so names, limits and reachability are not added to it.

### A slow Audio Storage

Measured on 2026-12-29 on the author's NAS (RustFS 1.0.7, one hard disk, btrfs). One request at a time on a quiet disk: PUT of 1.5 MB 0.8 to 2.6 s, DELETE 3.8 to 5.4 s. On a busy disk: PUT 5 to 12 s, DELETE 9 to 20 s. With 16 at once a DELETE took up to 60 s and some answered 503. Reads took milliseconds. RustFS syncs every write; its documentation requires that mode on a single node, so it stays.

- Today's cleanup gives a delete 5 s and stops after 5 failures in a row: it would never finish there. Deletes in an Audio Storage get 60 s, one at a time.
- A delete that failed or timed out may still be carried out, so its blob is in doubt until a listing no longer has it or 10 minutes have passed. A newer `LastModified` does not end the doubt: the old delete can remove the new upload. Plan and commit of a Book whose audio includes such a blob answer 503 `storage_unavailable` and ask for no upload of it. For the first 10 minutes after a start the same holds for blobs older than 7 days that no record uses, because the process before may have been deleting them.
- Do not delete in batches there: one recursive removal of 830 one-byte objects with the RustFS client had removed none of them after 17 minutes, when the container was recreated. One at a time makes progress, at about 15 s each on the busy disk, and a restart loses nothing.
- They must not hold `op` for that long: a commit or an unpublish of any Book would wait. Under `op`, mark the blob as being deleted; delete without the lock; a plan that needs a marked blob waits for it or asks for it again. A delete that timed out may still happen, so its blob stays marked until a listing shows whether it is gone.
- Freeing a long Book takes hours (2,000 files, about 3). FR-16 and FR-26 mean that it starts at once, and the Admin page shows what is still to be freed.

## Publish protocol (additive)

- `GET /api/publish/v1/storages` returns `[{name, label, main, usedBytes, limitBytes, reachable}]`. 404 means an older Hosting.
  A Storage is given 5 seconds. One that sends pages but cannot finish in that time is reachable, and `usedBytes` is what its last complete listing found plus what running plans send, and `null` (not known) before the first one since the start. Studio says that the used space is not known and does not refuse the Storage for it; the plan checks the limit.
- `plan` and `commit` bodies take an optional `audioStorage`. Hosting decodes strictly, so Studio sends it only when that route exists and lists more than one Storage.
- `GET /books/{id}` includes `audioStorage`.

## Studio and player (PR 3)

The Publish tab asks for the Storages when it opens (hook, not component). The choice is part of the publish request, not of the Book folder. In the player, a fallback fetch that fails without an HTTP answer, or a 503 with the code, while the device is online, shows the new message; other failures keep today's.

## Move Audio (PR 5)

- `internal/audiomove` (Hosting only): the queue, one worker, table `audio_moves` in `app.db` (book, from, to, state `queued|copying|stopped|done|cancelled`, files and bytes done and total, error, position, asked by).
- One Book: check limit and id; list the destination; copy each missing blob with a presigned PUT to the destination, reading from the source, so checksum enforcement is the same as for a publish; list again and compare size and ETag; under `op`, check that the record is unchanged, then write it with the new `audioStorage` and the old place in `retired`.
- `retired` counts as in use until `until`. After that the cleanup deletes those files, whatever their age, if nothing else uses them, and clears the entry. The worker asks for a cleanup when the next one is due. Moving back within 24 hours finds the blobs and drops the entry.
- Files of a queued or running move are in use at the destination.
- A record's `retired` entry is `{storage, until, files}`, one per Storage (`main` for the Main Storage). Its files are in use until `until`; then they are deleted by the same code as the files in `removed/`, and the entry is cleared from the record by a later write of it. A file that a record uses in that Storage again is taken off the entry, not deleted.
- Who else meets `retired`:
  - **Older Hosting** (PR 2 to 4) ignores it and plays from `audioStorage`. To it the old files are unused, so its cleanup deletes those older than 7 days, possibly before `until`; the new copies were checked, so only a link handed out in the last 6 hours breaks. A publish or unpublish by it drops the field, and the old files go by age. A Hosting from before PR 2 reads the Main Storage only, as ADR-0014 says.
  - **`storage migrate`** refuses while further Storages are configured, copies current files only, and writes no `retired`. The source keeps it. A retired file in a further Storage that the new Library no longer names is left there.
  - **Unpublish** within the 24 hours lists the retired files in `removed/<id>.json` too, so all of them are deleted at once.
  - **Publish again** within the 24 hours carries `retired` over, less the files the new record uses where they are. (If the record would be too large to read back, `retired` is dropped and the old files go by age.)
  - **A Storage in `retired` that is not configured** keeps its files until it is configured again. It does not stop the cleanup of other Storages: no Book has its audio there.
- A move whose write of the record failed keeps the copies held until a restart, because the write may have happened.
- The queue keeps one row per Book, the last move asked for. Its five tries are pauses of 30 s, 2, 5 and 15 minutes; a try that got more files across than any before starts the count again. A full, foreign, renamed or unconfigured Storage, and a lost or damaged file, stop the move at once. Waiting for a Storage that is still deleting is not a try. Continue puts the move behind those that wait.
- A file of the source is judged by what the copy reads of it (length and SHA-256), never by the answer of the destination, so a wrong key or clock is not taken for a damaged file. Lost: publishing the Book again from Studio sends it, then Continue. Damaged: a publish asks only for files the Storage does not hold at that size, and its commit refuses a changed one, so the Book is deleted on Hosting and published again. (A publish tried before the Delete keeps the file until its plan expires; a file another Book shares is not removed.)
- Asking for moves looks at the Library id of each Audio Storage concerned once, all at the same time, for 5 seconds at most, and the request is carried out in full though its sender is gone. A foreign or renamed Storage is refused; one that does not answer is accepted, and the move looks again before it copies.
- The end of a move that the database does not take is kept in memory and written before any other move starts; until then Continue and Cancel fail.
- The Storage asks the queue whether a Book is locked, through a small interface; publish, commit and unpublish answer 409 with `code: "audio_moving"`. A move is refused while the Book has an unexpired plan.
- Admin routes, behind the existing Admin guard: `GET|POST /api/admin/audio-moves`, `POST /api/admin/audio-moves/{id}/continue`, `DELETE /api/admin/audio-moves/{id}`. The page polls while a move runs. SSE is for Studio only (ADR-0006).

## Unpublish (PR 4)

- `Delete` first writes `removed/<id>.json` to the Main Storage (Audio Storage and file list), then deletes the record. The cleanup deletes the listed files whatever their age, except those in use by a record or a plan, and removes the entry once every file is gone. Startup reads the entries again. An entry whose record still exists comes from an interrupted unpublish and is dropped.
- A publish that resumes after a restart of Hosting has no plan in memory and can lose blobs to this. Its commit then answers that files are missing and Studio sends them again, as today.
- `DELETE /api/admin/books/{id}` behind the Admin guard. The Admin page calls the action **Delete** (FR-25); the route, `removed/` and the Go names speak of the same unpublish. `GET /api/admin/storages` and the list of Books on the Admin page come with this PR; Move Audio adds to them.
- Studio notices an unpublish made on Hosting (FR-27): when a Book is remembered as published there, its status and its readiness ask `HEAD /api/publish/v1/books/{id}`, which every Hosting answers and which carries no record; a 404 is asked again with `GET` to see that it is Hosting's own. Hosting's "not found" removes `publish.json`; no answer, or another 404, keeps it, and Studio does not ask again for 30 seconds.
- A record that the Storage failed to answer at startup is not "not found": the publish `GET` and every unpublish answer 503 for that Book. A record that is damaged still answers 404, so publishing again repairs it.
- The Admin page polls `GET /api/admin/storages/freeing` every 15 s while visible and while a reachable Storage has something left. It comes from memory and costs no storage request; the Storages are listed when the page opens and once when freeing ends.
- An entry ends too when its bucket has no `library.json` and a complete listing shows no blobs.
- Studio's question (FR-28) gets the freed space from `GET /api/publish/v1/books/{id}/frees`; an older Hosting has no such route and the question leaves the space out.

## Risks

- **The object store at home is reachable from the internet.** The key Hosting has reaches one bucket; the console and administration stay on the home network.
- **Home upload bandwidth** limits playback, and moving from the NAS back to the cloud.
- **Deleting too much.** Library ids, per-bucket use and `retired` each get a test that fails without them.

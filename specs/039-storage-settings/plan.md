# Plan 039

## Order

PR 1 brings the driver API and the folder driver without a visible change. PR 2 puts the Library on it for every kind. PR 3 moves the settings into `app.db`. PR 4 adds the Admin screen. Each can be deployed alone.

## Driver API (PR 1)

`internal/storage` holds the API, `internal/storage/s3` and `internal/storage/folder` the drivers, `internal/storage/drivertest` the shared tests. It starts from today's `objectAPI` in `internal/library/s3.go`:

- Needed from every driver: list a prefix page by page (key, size, MD5, time), open an object with an optional range, store a small object atomically, store a stream of known size and SHA-256 and refuse any other content, delete, check.
- Optional, asked for by interface: signed URLs for direct upload and download (S3), free space (folder).
- Errors every driver uses: not found, refused content, unavailable, refused access.
- Each driver declares its fields (name, required, secret), so that settings, checks and the screen have no code per kind outside the driver.
- What spec 037 learned about slow and doubtful deletes stays in the Library, not in the drivers.

An object in a folder is written to a temporary file in the same folder, checked, synced and renamed. Its MD5 is computed while writing and kept beside it, because a listing must answer without reading the files.

## Library on drivers (PR 2)

- `S3Store` becomes the only Library: buckets become Storages over a driver, with the same keys (`blobs/<sha256>`, `books/<id>/book.json`, `library.json`, `removed/`).
- Without direct upload, a plan answers with a URL of Hosting itself: `PUT /api/storage/v1/<name>/blobs/<sha256>`, signed with an expiry over name, hash, size and type. The key for this is derived from the session key. Studio already sends a file to any URL a plan names, so it does not change. The address comes from Hosting's public URL, never from the request.
- Without direct download, Hosting answers the Listener's request itself, behind the same guard as today's `fs`.
- `copyBlob` of Move Audio stores through the driver's stream call instead of a presigned PUT, so that every pair of kinds works.
- Change of layout for `fs`: per Book, hard links from `library/<id>/` into `blobs/` (a rename where links are not possible), then the record. A Book counts as carried over when its record is written. The old folders are removed after all records are there. Going back to an older version afterwards needs the backup; DEPLOY.md says so.
- `storage migrate` keeps working from and to the environment settings until those are gone, then says to use the Admin page.

## Settings (PR 3)

- Table `storages` in `app.db`: name, label, kind, fields as JSON without secrets, encrypted secrets, limit, takes audio, main, position, time of change.
- `internal/secretbox`: AES-256-GCM from the standard library, a random nonce for each value, and the Storage name plus field name as associated data, so that a value cannot be moved to another row. The key is 32 random bytes in base64, used through HKDF. A short check value tells a wrong key from damaged data. A key file must not be readable by others.
- The Library gets a way to add, replace and remove a Storage while it runs. Under `op`: refuse while a plan, a move, a hold or a delete uses it. A cleanup that runs keeps the driver it started with.
- Start: open `app.db`, read settings, or import them from the environment in one transaction, then open the Main Storage in the background with growing pauses. The Library is `starting`, `none`, `locked`, `unreachable` or `ready`; every state but `ready` answers 503 with a code. `/healthz` stays 200, so that a container is not restarted for a Storage that is off.
- Deleting is off until every record was read and every Storage a record names is configured, as in spec 037.

## Admin (PR 4)

- Routes behind the existing Admin guard: `GET|POST /api/admin/storages`, `PUT|DELETE /api/admin/storages/{name}`, `POST /api/admin/storages/check`, `GET /api/admin/storage-kinds`.
- One form, drawn from the fields of the kind. Secrets are write-only inputs with `autocomplete="off"`. A list with label, kind, state, used and free.
- Each change is logged with the Admin, the Storage and the names of the fields, never values.

## Risks

- **An Admin account can now point Hosting at a server.** Endpoints must be `https`, redirects are not followed, answers of the other side are not shown, and a saved secret is not sent to a new address (FR-10).
- **The backup of `app.db` and the master key belong in two places.** DEPLOY.md says so, and that a lost key costs only the entering of the secrets.
- **Audio in a folder passes through Hosting** and uses the server's bandwidth. The page says so where a folder is added.
- **The change of layout touches every file of an `fs` Library.** Links first, removal last, tests that stop it at every step, a backup before it in DEPLOY.md.

## Constitution

V is amended by ADR-0015: Storage secrets may be kept encrypted in Hosting's database. All other secrets stay in the environment.

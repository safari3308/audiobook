# ADR-0005: Pluggable Storage; Content-Addressed Blobs in S3

- **Status:** Accepted
- **Date:** 2026-12-20
- **Amended by:** ADR-0014 (audio may live in another Storage; the files of an unpublished Book do not wait 7 days)

## Context

Hosting runs on a small self-hosted server. The author wants the **Library**'s files in free S3-compatible object storage (Oracle Cloud Always Free, 20 GiB) and may move back to a Synology NAS if a limit is reached. S3 has no rename, so ADR-0002's folder swap does not carry over.

## Decision

- **Storage** is selected by `AUDIOBOOK_STORAGE=fs|s3`, one backend at a time. `audiobook storage migrate --from X --to Y` copies the Library in either direction. There is no tiering or automatic failover.
- The interface is at Library level (plan, stage or presign, verify, commit, delete, list, open), not per file, because the backends commit differently. `fs` keeps the folder layout of ADR-0002.
- In `s3`, files are immutable blobs `blobs/<sha256>`; `books/<id>/book.json` maps each package path to a hash. Commit is one atomic PUT of that manifest. Unchanged files are never copied.
- Studio uploads directly with presigned PUTs issued by Hosting; Studio never holds S3 credentials. The presigned PUT signs `x-amz-checksum-sha256`, which Oracle enforces (confirmed by a spike on 2026-12-20), so the object store rejects a body that does not match. At commit Hosting also checks each blob's size and ETag (MD5) against the plan. SHA-256 is the key for the incremental plan.
- Listeners receive short-lived presigned GET URLs (about 6 hours); the bucket is private and needs CORS and Range. A blob's key has no extension, so the GET asks for the type with `response-content-type`, taken from the package path, and uploads are signed with that `Content-Type`. WebKit plays no untyped audio; for a store that ignores the parameter the player retypes the bytes itself. Blobs are served `Cache-Control: immutable`. The PWA service worker caches audio by stable path, ignoring the query string.
- Only the Book package moves. Progress, SQLite, staging and config stay on the Hosting server.
- Unreferenced blobs older than 7 days (longer than the longest publish job; 24 hours until long Books) are deleted in the background, after an unpublish and once a day, so that a commit waits for one delete and not for all of them. Blobs a current publish plan relies on are kept. Blobs are deleted one by one: multi-object delete needs a request checksum, and which one our providers accept has not been verified.
- Hosting counts its S3 requests per day, shows them in `/api/hosting/status` and warns past `AUDIOBOOK_S3_REQUEST_WARN`. The free-tier request cap is unconfirmed, so it is measured, not assumed.
- The Library index is held in memory with a local copy and rebuilt from the bucket at startup.
- Client library: minio-go (pure Go, path-style addressing, presigning).

## Consequences

- Hosting's disk and bandwidth no longer limit audio; Oracle's request cap might.
- The bucket is not a browsable folder per Book; `storage migrate` rebuilds folders for `fs`.
- Direct upload means Hosting cannot hash the bytes itself; integrity rests on the enforced SHA-256 checksum plus size and MD5 ETag at commit. The spike (`scripts/s3spike`) confirmed on Oracle that presigned PUT and GET, Range, ETag equal to MD5, overwrite, delete and a CORS header work.
- Constitution IV and V are amended accordingly.

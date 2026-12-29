# Spec 005: Pluggable Storage

Issue: #16. Design: ADR-0005. Builds on spec 004 (publish protocol).

> Several Storages at once, and audio in a Storage of its own: spec 037 and ADR-0014.

## Goal

Hosting keeps the Library on the server's filesystem (`fs`, today's behaviour) or in S3-compatible object storage (`s3`, target Oracle Cloud Always Free). One backend at a time, chosen by configuration. `audiobook storage migrate` moves the Library either way.

## Configuration (Hosting only; secrets from env only, never logged or returned)

| Variable | Meaning |
| :-- | :-- |
| `AUDIOBOOK_STORAGE` | `fs` (default) or `s3` |
| `AUDIOBOOK_S3_ENDPOINT` | host of the S3 API, for example `<namespace>.compat.objectstorage.<region>.oraclecloud.com` (https always) |
| `AUDIOBOOK_S3_REGION`, `AUDIOBOOK_S3_BUCKET` | signing region and bucket |
| `AUDIOBOOK_S3_ACCESS_KEY`, `AUDIOBOOK_S3_SECRET_KEY` | credentials (secret) |
| `AUDIOBOOK_S3_REQUEST_WARN` | warn when one day's S3 requests pass this number; 0 turns the warning off |

With `s3`, all four of endpoint, region, bucket and keys are required or Hosting refuses to start. Path-style addressing is used.

## Interface (`library.Storage`)

`List`, `Get`, `Plan`, `Put` (fs only), `Commit`, `Delete`, `Open` (read one file of a published Book), `Locate` (where a Listener's player fetches a file: a local path for fs, a presigned URL for s3), `GC`, `GCRequested` (tells Hosting to run GC before the daily run), `Stats`. `library.Store` becomes the `fs` implementation with unchanged behaviour.

## Protocol changes (additive)

- `File` gains an optional `md5` (32 hex). Studio always sends it; the s3 backend requires it.
- `PlanResult` gains `uploads`: for each needed path a presigned `PUT` (`url`, `headers`). Present only for s3. When absent Studio uploads through Hosting as before.
- Presigned PUTs sign `x-amz-checksum-sha256`, so the object store itself rejects a body that does not match (verified against Oracle in the spike). The URL lifetime is 6 hours; when a publish takes longer, Studio asks for a new plan (spec 004). Studio sends no Authorization header to the object store and accepts only `https` upload URLs (plain `http` only for loopback).
- `commit` on s3 lists the blobs once and checks each referenced blob exists with the planned size and an ETag equal to the planned MD5, then writes the manifest.

## s3 layout

- `blobs/<sha256>`: immutable file content. A blob is never overwritten.
- `books/<id>/book.json`: the published manifest plus the file list (`path`, `size`, `sha256`, `md5`). One PUT of this object is the commit. It is at most 16 MB; commit refuses a larger one, because it could not be read back at startup.
- Commit refuses to replace an existing `book.json` unless `overwrite` is set.
- Commit, Delete and the blob deletes of GC never overlap. GC lists the blobs, then deletes them one at a time. A Commit, Delete or Plan that waits goes before the next blob delete, which may take at most 5 seconds; after it GC checks again which blobs are in use, so a Book committed after the listing keeps its blobs. The manifest delete of an unpublish has 10 seconds, so an unpublish that waits for GC only answers within 15 seconds, below the 30 seconds Studio waits.
- A plan keeps GC away from every blob of its file list, so a Book can be published again while its cleanup runs and reuses what is still there. The latest plan of a Book counts, for 7 hours (the upload URLs last 6), in memory only. A commit of the same files or an unpublish ends it earlier.
- If any manifest could not be read at startup, GC refuses to run until restart, so it can never delete the blobs of a Book missing from the index.
- Unpublish deletes `books/<id>/book.json`, asks for a GC and answers without waiting for it.
- GC deletes blobs no manifest references that are older than 7 days, which is longer than one publish job can last (20 plans of 6 hours). It runs in the background on Hosting after unpublish and once a day, never on commit, and one at a time; an unpublish during a run causes another run after it. It has no overall time limit. It gives up after 5 failed deletes in a row and stops when Hosting shuts down; what is left goes in the next run. `storage migrate` never runs it.
- The Library index (manifests) is kept in memory, loaded from the bucket at startup and updated on commit and delete.

## Counters and status

Hosting counts requests to the object store per UTC day. `GET /api/hosting/status` reports `{storage, requestsToday, requestWarn, warning}`. A warning is also logged once per day when the threshold is passed. The figure is an estimate of what Hosting causes: it counts Hosting's own calls plus one per presigned URL it issues, but not the bytes-level Range requests players make or Studio's direct uploads.

## Migration

`audiobook storage migrate --from fs|s3 --to fs|s3 [--data-dir DIR]` reads each Book from the source and publishes it into the destination through the same plan, upload and commit steps (overwrite on). Existing Books in the destination are replaced. `publishedAt` becomes the migration time. It prints one line per Book and exits non-zero if any Book failed. Source and destination must differ.

## Out of scope

Listener playback routes and the PWA (slice 5), tiering or automatic failover, multipart uploads (files are at most 200 MB), versioned buckets.

## Acceptance

- All spec 004 tests pass unchanged against the `fs` backend through the interface.
- The s3 backend is tested against an in-memory object store fake: plan skips existing blobs, commit verifies size and ETag, overwrite needs confirmation, unpublish plus GC, index rebuild at startup, request counting.
- Studio uploads to presigned URLs without the bearer token and rejects non-https upload URLs.
- Migration works fs to s3 and s3 to fs and keeps every file byte for byte.

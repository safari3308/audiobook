# Tasks: Pluggable Storage

- [x] Spike on a real Oracle bucket (`scripts/s3spike`): presigned PUT/GET, Range, ETag equals MD5, enforced SHA-256 checksum, CORS header, overwrite, delete.
- [x] `library.Storage` interface; `Store` is the `fs` implementation; `File.MD5`, `PlanResult.Uploads`, `Open`, `Locate`, `GC`, `Stats`.
- [x] `S3Store`: content-addressed blobs, manifest commit, overwrite check, index at startup, GC with grace period, request counter; minio-go adapter.
- [x] Config `AUDIOBOOK_STORAGE` and `AUDIOBOOK_S3_*`; Hosting opens the chosen backend; daily GC; storage stats in `/api/hosting/status`.
- [x] Studio: MD5 in the plan, direct presigned uploads without the publish token, https-only upload URLs.
- [x] `audiobook storage migrate --from --to` through the same plan, upload and commit steps.
- [ ] Re-run the spike with the signed-checksum checks against the real bucket (needs the user's credentials).
- [x] Listener playback routes using `Locate` (slice 5, see spec 006).

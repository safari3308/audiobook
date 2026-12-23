# Tasks: Reader and player PWA

- [x] `AUDIOBOOK_DEV_NO_AUTH` (Hosting on loopback only) and closed-by-default Library routes.
- [x] `GET /api/library`, `/api/library/books/{id}`, `/api/library/books/{id}/files/{path}` (Range for local files, redirect for object storage).
- [x] Library, Book and combined reader/player pages; sentence highlight, tap-to-seek, speed 0.75-2.5 in 0.05 steps, seamless Part advance, Media Session.
- [x] Reader settings (text size, line spacing), Reading and Downloads tabs.
- [x] Offline per Chapter through the Cache API (all or nothing), blob-URL audio, manifest fallback.
- [x] PWA manifest, icons, service worker (app shell only, never `/api/`), Hosting-only registration.
- [x] en and vi catalogs.
- [ ] Check on a real phone: install to home screen, lock-screen controls, airplane-mode playback of a downloaded Chapter, storage persistence (not verifiable in this environment).
- [ ] Check that the real bucket answers with the asked type (`scripts/s3spike`).
- [ ] Check playback of a Library stored in the S3 backend with the real bucket (presigned redirect and Range through the browser).

# Plan: Reader and player PWA

Backend: `internal/server/hosting_library.go` serves the Library read API from `library.Storage` (`List`, `Get`, `Locate`). Local files go through `http.ServeContent` (Range); object storage answers 302 to a presigned GET. The routes are closed (401) unless `AUDIOBOOK_DEV_NO_AUTH=true` on a loopback Hosting address; slice 6 replaces that gate with sign-in.

Frontend (`web/src`): `api/library.ts` (types, URL builders, network-first manifest with offline fallback), `lib/playback.ts` (pure time and Sentence maths), `lib/offline.ts` (Cache API downloads, index in localStorage), `lib/mediaSession.ts`, `hooks/usePlayer.ts` (one audio element across Parts), pages for Library, Book, Listen, Downloads, Reading and reader settings.

PWA: `web/public/manifest.webmanifest`, SVG icons and `sw.js` (precaches the shell, caches fingerprinted assets, ignores `/api/`). Registered only when `/api/info` reports Hosting. The server sends `sw.js` and the manifest with `no-cache`.

Risks: iOS may evict offline storage (we request persistent storage and show usage); autoplay of the next Chapter needs a user gesture on the first play; real-device behaviour is checked by hand.

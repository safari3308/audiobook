# Plan 014

## Backend

1. `internal/book`: `Contributor`, role set, `Manifest.Contributors/Credits`, `NewBook` fields, validation (`CleanContributors`, `CleanCredits`), `Store.UpdateMetadata` takes them (nil = keep), `Create` stores them.
2. `internal/importer/epub.go`: parse `dc:contributor` (+`opf:role`), `dc:publisher`, `dc:description`.
3. `internal/export`: `Write(w, Source, Options)` with `Source` = manifest + cover reader + chapter loader; `Check(...)` for warnings. Pure functions over an interface so tests need no Store.
4. `internal/server/studio_export.go`: check and download routes; stale-audio count from `narrate.Manager.Chapters` when available.

## Frontend

- `api/books.ts`: contributor and credits fields; `api/export.ts`: `check`, `downloadUrl`.
- `BookMetadataForm`: Contributors editor and Credits.
- `ExportPanel` + fourth Inspector tab.

## Order

Metadata first (own commit), then Export (own commit), then UI.

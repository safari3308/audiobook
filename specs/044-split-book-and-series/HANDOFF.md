# HANDOFF — Spec 044 (Split Book & Series)

- Repo/branch: `audiobook` on `feat/044-split-book-and-series-ui` (PR 2, after PR #118 merged)
- Status: T1–T7 done; T8 built/verified/PR open (pending blind review and merge)
- Scope: `api/{books,library}.ts`, `lib/{series,splitBook}.ts`, `SplitBookDialog`, `BookMetadataForm`, `BookList`/`BooksPage`/`BookPage`, `useSeriesNeighbors`, `LibraryPage`/`ListenBookPage`/`ListenPage`/`ChapterView`/`ReadingPage`, Lingui `en`/`vi` (0 missing)
- Gates: `pnpm run lint` clean, `pnpm test` 132/132 files (1541/1541 passed), coverage 93.98% stmts / 95.07% lines on changed files, `pnpm run build` ok, `gofmt -l .` clean, `go vet ./...` clean, `CGO_ENABLED=0 go build ./...` clean
- Next step: Blind review on PR 2, apply fixes, squash-merge, check off `T8`, then author runs `T9` acceptance checklist

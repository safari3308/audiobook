# Plan: Import and Chapter Editing

## Backend packages

- `internal/book`: types, `Store` (folder layout, atomic writes, mutex), id validation, chapter operations (rename, exclude, merge, split, edit and delete paragraph).
- `internal/text`: `Clean`, `SplitSentences(lang)`, `DetectLanguage`, `SentenceID`, `BuildParagraph`.
- `internal/importer`: `Import(filename, io.ReaderAt/bytes) (*Result, error)` dispatching to `epub.go`, `txt.go`, `markdown.go`; shared HTML-to-paragraphs in `htmltext.go`.
- `internal/server/studio_books.go`: handlers, wired through `server.Deps{Books}`; `cmd/audiobook` creates the store under `<data-dir>/books` in Studio mode only.
- Dependencies: `golang.org/x/net/html`, `golang.org/x/text/unicode/norm` (pure Go).

## Frontend

- `src/api/books.ts`, hooks `useBooks`, `useBook`, `useChapter`, presentational `BookList`, `ImportDropZone`, `BookMetadataForm`, `ChapterList`, `ParagraphList`, pages `BooksPage`, `BookPage`, `ChapterPage`, a `ConfirmDialog`.

## Constitution check

- [x] Pure Go. [x] Path safety by id validation, archive limits. [x] Lingui. [x] Presentational components. [x] 80% coverage.
- ADR-0002 says `chapters/NN.json`; this slice uses `chapters/<chapter-id>.json` so merge and split do not renumber files. ADR-0002 is updated in the same PR.

# Plan 013

## Backend

- `narrate.BuildPreview(bookDir, chapterID, voice, speed, paragraphs)` returns `PreviewInfo` from the Record and the Part timing files, shifting each Part's Sentence times by the Part offsets (same arithmetic as the Listener reader's `chapterSentences`).
- Route in `studio_narration.go`; errors map through `writeStoreError`; a missing or damaged timing file for a listed Part is reported as `state: "none"` rather than a 500.

## Frontend

- `api/narration.ts`: `PreviewInfo` and `narrationApi.preview`... named `chapterPreview` (the voice `preview` already exists).
- `usePlayer`: new optional `audioUrl(partIndex)`; default keeps Hosting's `fileUrl`.
- `pages/PreviewPage.tsx`: loads chapter text (`booksApi.chapter`) and preview info, builds a `ChapterRef`, runs `usePlayer`, renders `Reader` and `PlayerControls`.
- `App.tsx`: nested route; `ChapterPage` gets a Preview link; `BookPage` header gets a Preview button.

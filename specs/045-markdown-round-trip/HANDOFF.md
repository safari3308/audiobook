# HANDOFF — Spec 045 (Markdown Round-trip)

- **Repo:** `audiobook`
- **Branch:** `feat/045-markdown-round-trip-ui`
- **PR:** PR 2 (opened from `feat/045-markdown-round-trip-ui`; PR 1 merged as #120)
- **Completed:** T1–T4 (backend + API, merged), T5 (`books.ts`, `markdownDiff.ts`, `useMarkdownRoundTrip.ts` + tests), T6 (`ReplaceMarkdownDialog.tsx`, `BookPage.tsx` wiring for Tiptap/Fast View/Introduction, `consoleMessage.ts` + tests), Lingui `en`/`vi` extracted & translated (38/38, 0 missing)
- **Gates:** `eslint` clean, `vitest run` 136/136 files (1576/1576 tests), `vite build` + `web/dist/.gitkeep` restored, `gofmt`, `go vet`, `CGO_ENABLED=0 go build` green; coverage >= 83% stmts / >= 85% lines on new/modified frontend files
- **Open findings / blockers:** none
- **Next step:** Run blind review on PR 2, apply fixes, merge (closes T7), then T8 author acceptance checklist

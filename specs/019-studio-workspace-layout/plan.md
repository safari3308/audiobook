# Plan 019

Web work plus one small endpoint. Move existing panels before restyling them, so their behaviour and tests carry over.

1. **Pure logic first** (`web/src/lib`, tests before components): `bookAction.ts` (the primary-button table), `chapterRow.ts` (dot, right text, menu items for a Chapter), `chapterFilter.ts` (state filters, sticky open Chapter), `selection.ts` (toggle, range over visible rows).
2. **Shared parts** (`components`): `Menu` (menu button, from what `TabMenu` already does), `Popover`, `Drawer`. No new dependency.
3. **Server:** `book.Store.SetExcluded(ids, excluded)` under the store's lock, one manifest write; handler in `studio_books.go`; `booksApi.setExcluded`.
4. **Book action bar:** `BookActionBar`, `VoicePopover`; split `NarrationControls` into a `useNarrationActions` hook (start, pause, resume, set voice, preview voice) and these components. `NarrationStorage`'s actions move to the ⋯ menu with `ConfirmDialog`.
5. **Drawer:** `Inspector` becomes the drawer's content; remove `useInspectorTab` and its stored key.
6. **Chapter list:** rebuild the row, selection bar and filter menu; `ROW_HEIGHT` becomes 36; keep `WindowedRows`. `GapPanel` stays as it is.
7. **Chapter page:** `ChapterToolbar` with a find row; `ChapterPlayer` built on `usePlayer`, replacing `ChapterAudio`.
8. **Panel and shell:** `BottomPanel` moves under both columns, its collapsed line replaces `StatusBar`; `StudioShell` loses the sidebar.
9. **Books page:** top bar, settings menu, page-wide drop, row status hook limited to a few requests at a time.
10. i18n and vi strings, `docs/design/README.md`, roadmap row 18, real-browser checks at 1440 and 1024 px on the 2,010-Chapter Book with the fake TTS service.

## Decisions

- **Drawer, not a dialog.** The author checks Chapters while filling in details; a modal would hide them.
- **An unsaved voice is dropped when the popover closes.** Before, a picked but unsaved voice could be saved by "Narrate again", which was easy to miss. The bar now always shows the voice that will be used.
- **Row status from existing endpoints on the Books page.** Rejected: adding counts to the list endpoint, which would read every Chapter file of every Book before the page shows.
- **A bulk endpoint for Exclude only.** Narrating many Chapters already takes a list of ids.
- **One PR.** Half of the new layout with half of the old one would leave actions in two places. Commits follow the steps above.

## Risks

- `BookPage` and `ChapterPage` tests query the old layout. Change what they look for, not what they check; every removed test needs a reason in the PR.
- The stale-audio fix (`fix/stale-audio-and-split-text-loss`) must be merged first: the player relies on the versioned audio URL.
- `GET /narration` takes up to about 0.7 s on a very large Book, so Books rows load a few at a time.

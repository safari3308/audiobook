# Plan 011 — Studio desktop layout

Frontend only. No Go changes, no API changes.

## Structure

- `StudioShell`: sidebar + main, `min-w-[1024px]`.
- `BooksPage` + `BookList`: table layout, same props and callbacks.
- `BookPage` is the workspace (route element for `books/:id`, with `chapters/:cid` nested). It loads `useBook` and `useNarration` once, owns the shared state (error, saving, narrate start, gap review, search text) and renders the header, the rail, `<Outlet />` and `Inspector`. The Chapter page tells it to reload through `useOutletContext` (`WorkspaceContext`). Extracting the rail into its own component is a possible later cleanup; it was not needed to meet the spec.
- The rail is the search box, the Chapter numbers toggle, the count and `ChapterList`.
- `ChapterList` now windows its rows (`WindowedRows`): `@tanstack/react-virtual`, fixed row height 64 px (two lines), overscan 8, scrolls to the open Chapter only when the open Chapter changes.
- `Inspector` (new): tabs Metadata, Narration, Publish; reuses `CoverEditor`, `BookMetadataForm`, `NarrationPanel`, `PublishPanel` unchanged.
- `BookPage` becomes the empty centre ("Select a Chapter"); `ChapterPage` renders in the centre and loses its "Back to book" link.
- Pure helpers in `lib/chapterFilter.ts` (diacritic-insensitive title match) so components stay presentational.

## Dependencies

`@tanstack/react-virtual` (MIT, no native code). Nothing else.

## Risks

- jsdom has no layout: tests mock element sizes (`getBoundingClientRect`, `offsetHeight`) for the virtualizer.
- Scroll position must survive reloads of the Book (`book.reload()` after every action): keep the scroll element mounted and rows keyed by Chapter id.

## Widths

Sidebar 192 px; rail and inspector 256 px each below 1280 px and 380 / 360 px from 1280 px up. At 1024 px the centre column keeps about 320 px (readable but tight); it is comfortable from 1280 px.

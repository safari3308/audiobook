# Plan 011 — Studio desktop layout

Frontend only. No Go changes, no API changes.

## Structure

- `StudioShell`: sidebar + main, `min-w-[1024px]`.
- `BooksPage` + `BookList`: table layout, same props and callbacks.
- `BookWorkspace` (new layout route, element for `books/:id`): loads `useBook` and `useNarration` once, owns the shared state now in `BookPage` (error, saving, narrate start, gap review), and renders header, `ChapterRail`, `<Outlet />` and `Inspector`. Children get data through `useOutletContext` or props.
- `ChapterRail` (new): search box, gaps toggle, selection bar, `VirtualChapterList`.
- `VirtualChapterList` (replaces the `<ol>` in `ChapterList`): `@tanstack/react-virtual`, fixed row height 44 px, overscan 8, `scrollToIndex` for the current Chapter.
- `Inspector` (new): tabs Metadata, Narration, Publish; reuses `CoverEditor`, `BookMetadataForm`, `NarrationPanel`, `PublishPanel` unchanged.
- `BookPage` becomes the empty centre ("Select a Chapter"); `ChapterPage` renders in the centre and loses its "Back to book" link.
- Pure helpers in `lib/chapterFilter.ts` (diacritic-insensitive title match) so components stay presentational.

## Dependencies

`@tanstack/react-virtual` (MIT, no native code). Nothing else.

## Risks

- jsdom has no layout: tests mock element sizes (`getBoundingClientRect`, `offsetHeight`) for the virtualizer.
- Scroll position must survive reloads of the Book (`book.reload()` after every action): keep the scroll element mounted and rows keyed by Chapter id.

# 011 — Studio desktop layout

Studio reused the mobile-first Hosting styles and looks poor on a desktop. This slice gives Studio its own desktop-only layout (designs in `docs/design/studio/`) and windows the Chapter list so a Book with thousands of Chapters stays fast. It changes no API, no Book package and no Hosting screen.

## Decisions

- **Studio is desktop-only.** The minimum width is 1024 px; below that the page scrolls sideways, there is no mobile layout. **Hosting** stays mobile-first. Constitution VI is amended to say so.
- No bottom navigation, no 48 px touch-target rule in Studio. Rows and controls use compact desktop density (min height 36 px).
- The Nocturne Audio tokens are unchanged.

## Behaviour

- **Shell:** a fixed left sidebar (brand, Books link, language switch at the bottom) and a main area that fills the rest of the window. The old centred `max-w-5xl` column is gone.
- **Books page:** a top bar with the title and an Import button (the drop zone stays as the import target); a table with cover, title and author, language, Chapter count and a Delete action.
- **Book workspace** (`/books/:id` and `/books/:id/chapters/:cid`): three columns inside the main area.
  - Left rail (380 px): Chapter search box, the Gaps panel behind a "Chapter numbers" button, and the windowed Chapter list. A row shows the include checkbox, number, title, and the narration badge. Selection checkboxes and "Narrate selected" stay, shown as a bar at the top of the rail.
  - Centre: the Chapter editor (`/books/:id/chapters/:cid`), or a short "Select a Chapter" note at `/books/:id`.
  - Right inspector (360 px) with tabs **Metadata** (Cover, title, author, language), **Narration** (the narration panel) and **Publish** (the publish panel).
  - A header over all three: Back to Books, the Book title and Chapter count.
- **Windowed Chapter list:** only the rows in view (plus a small overscan) are in the DOM, so 2,000+ Chapters render at once. The row height is fixed. Opening a Chapter scrolls its row into view. The "only gaps" filter and search narrow the list; the count shows "n of total".
- **Per-row actions** stay on the row (Narrate / Narrate again, and Split at headings where a gap is flagged) as compact buttons; the rail is 380 px wide. Merge with next stays in the Chapter editor header.
- Search over Chapter titles is client-side, case-insensitive and diacritic-insensitive (Vietnamese titles).

## Not in this slice

Preview, Export, Contributors and Credits fields, the SSE stream and Narration Feed, the Narration queue view, a Settings page, the TTS status chip. The inspector has room for the Export tab later.

## Acceptance

- At 1280 px wide the three columns fit without sideways scroll; at 1024 px they still fit (the centre column is narrow there, see plan).
- A Book with 2,010 Chapters renders fewer than 60 Chapter rows in the DOM and scrolls without lag.
- Every action that worked on the old Book page and Chapter page still works (narrate, Narrate again, include, split at headings, gaps, bulk split, undo, rename, merge, search, edit paragraphs, publish, cover, metadata).
- Existing tests are updated, new ones cover the shell, the books table, the workspace, the windowed list (rows rendered, scroll-into-view, title search) with at least 80% coverage on new and modified code. `pnpm run lint`, `pnpm test` and `pnpm run build` pass.

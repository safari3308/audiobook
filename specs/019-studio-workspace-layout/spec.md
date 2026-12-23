# Spec 019: Studio workspace layout

Slice 18, part 1 of the Studio workspace redesign. Studio only, desktop only (1024 px and wider). Designs: `docs/design/studio/workspace`, `workspace-book-details`, `workspace-console` (voice popover and action bar only) and `books-home` (pictures removed from the repository, see `docs/design/README.md`). The Book package contract does not change. Replaces the layout parts of specs 011, 016 and 017 named below; their other behaviour stands.

The redesign has four more parts, each with its own spec and PR: 020 page-like editor with autosave and history, 021 reflow paragraphs, 022 Console (ADR-0008), 023 rich text.

## Why

At 1440 px the workspace shows four columns. The app sidebar and the Inspector are always open and rarely used, so the Chapter column gets about 35 % of the width and its text about a fifth of the height. Each Chapter row has two checkboxes with no explanation. The audio player sits above the text. The narration controls sit under the open Chapter, so they look like they belong to that Chapter although they act on the whole Book. Actions on the Book, on a Chapter and on a selection are mixed.

## Behaviour

### A. Two columns

- The Book page has a **Book action bar** on top, the Chapter list (320 px) on the left, the open Chapter on the right, and the bottom panel under both at full window width.
- There is no app sidebar on any Studio page and no permanent Inspector.
- At 1024 px the list narrows to 280 px and the Book title truncates first. No control is clipped and the page never scrolls sideways.

### B. Book action bar

Left to right: back to Books, Book title, progress ("12 of 2,009 narrated" with a thin bar; the total counts included Chapters only), voice button, one primary button, ⋯ menu.

**Primary button.** The first matching row wins:

| Condition | Button | Action |
| :-- | :-- | :-- |
| A job runs for this Book | Pause | Pauses it; the progress text becomes "Narrating 14 of 2,009" |
| No Narrator Voice is saved | Choose a voice | Opens the voice popover |
| A paused job has Chapters left and the voice did not change | Resume | Resumes it |
| Included Chapters are not narrated, failed or outdated | Narrate remaining | Narrates them and skips the ones that are up to date |
| Everything is up to date | Publish | Opens the drawer on Publish |

- When the TTS service is not reachable, ffmpeg is missing or the status is still loading, the narration buttons are disabled and the reason is visible text in the bar, linked with `aria-describedby`. Pause stays enabled. A reason that is too long for the bar is cut and has the full text as its tooltip; it never pushes the title or the buttons away.
- When a paused job exists and other Chapters also need audio, Resume is the primary button and "Narrate remaining" is the first item of the ⋯ menu.
- When the text or the voice made audio outdated, the progress text adds "3 outdated"; it is a button that turns on the Outdated filter.

**Voice button.** Shows the saved voice and speed. It opens a popover with Voice, Speed, Preview voice and Save. While a job runs, Voice, Speed and Save are disabled with "Pause narration to change the voice." and Preview voice still works. An unsaved choice is dropped when the popover closes, so narration always uses the saved voice. This replaces spec 018's "Narrate again saves first".

**Voice list.** The popover lists the voices with the details the TTS service sends, in place of a native select.

- `GET /api/studio/tts` passes on `displayName`, `region`, `speakingRate`, `source` and `default` for each voice. All are optional, because older services do not send them. The id is what is saved and sent for synthesis.
- A voice is always shown by its label: display name, else name, else id. The id follows in small text when it differs from the label.
- One quiet line under the label: gender, region for the Book's language, style, speaking rate. Missing values are left out. Gender and region are not shown twice; without a region field the description is shown as it is.
- "Your voices" (source `service` or `bundle`) come before "Built-in". Without a source there is one list without headings. The service's default voice for the language is marked.
- A search field matches label, id and description and ignores Vietnamese accents; a filter offers All, Female and Male.
- The list is a listbox: arrow keys, Home and End move the choice, and Down in the search field goes to the list.
- A saved voice that the service does not list stays visible by its id with "Not available now".

**What is narrated anew.** Narrating a Chapter that is up to date makes a new take of every passage. A failed or outdated Chapter is narrated again without that: finished passages that did not change are reused, so only the changed or failed ones are sent to the TTS service. A selection is one request: when it holds at least one up-to-date Chapter, every selected Chapter gets a new take.

**Narrate outdated.** "Narrate outdated (3)" narrates exactly the outdated included Chapters in one action and reuses finished passages. It is in the ⋯ menu while there are outdated Chapters, and a button under the search row while the Outdated filter is on. The button is hidden while a search narrows the list, because it would also act on Chapters that are not shown.

**⋯ menu.** Narrate outdated (when there are any) · Preview · Book details, Publish, Export · Chapter numbers · Clear chunk cache (with its size), Clear audio. The two Clear items ask for confirmation with spec 018's text and keep its guards; a disabled item shows its reason.

### C. Book drawer

- Book details, Publish and Export open in one 440 px drawer over the right side, below the action bar and above the bottom panel. It has three tabs and keeps today's contents of the Inspector tabs.
- It is not modal. From 1280 px the Chapter column gives up the drawer's 440 px, so its tabs, toolbar, text and player stay usable. On narrower windows there is no room for both: the drawer covers part of the Chapter until it is closed, and the list stays usable. The close button and Escape close it, and focus returns to what opened it. It is closed when a Book is opened; the last used tab is no longer remembered.
- Book details keeps its Save button in this slice. Closing with unsaved changes asks first, and so does leaving by the All books link, closing the tab or reloading. Browser Back inside the app does not ask.

### D. Chapter list

- One line per row, 36 px: state dot, title, and a short text on the right only when it says something: duration, "42%", "Failed", "Outdated" or "Excluded". A Chapter that is not narrated has an empty dot and no text; screen readers hear "Not narrated". Pointing at a row swaps the dot for the checkbox, so the state, and the reason of a failure, are in the tooltip of the title.
- Running and Outdated differ by shape as well as colour (Running is a ring that pulses, or a still ring with reduced motion; Outdated is a half-filled dot). Colour is never the only cue.
- **One checkbox, for selecting.** It takes the dot's place on hover, on keyboard focus, and on every row while anything is selected. Shift-click selects a range of the visible rows. Escape clears the selection. Only rows that are shown can be selected, so no action reaches a Chapter the author cannot see: changing the filter or the search clears the selection, and a row that leaves the list leaves the selection. A successful Narrate, Include or Exclude clears it too.
- _Added later:_ **Select all.** A checkbox at the head of the list, in line with those of the rows, stays in one place in the search row and in the selection bar. It is empty, partly ticked or ticked. From empty or partly ticked a click selects every row shown, also those the windowed list has not drawn; from ticked it clears the selection. It is disabled when no row is shown; it stays focusable then. The open Chapter that a state filter lists only because it is open is left out of it, so that one finished Chapter does not make "Narrate again" redo all the others; it can still be ticked by hand. Its name and tooltip are "Select all shown chapters". To fit 280 px beside it, the selection bar shows the number alone ("3 selected" stays its accessible text and tooltip), and the search field says "Search…" while a filter's name shows.
- An excluded Chapter is dimmed. It can be selected so that it can be included again.
- The row's ⋯ menu, shown on hover and focus: Narrate or Narrate again, Preview, Include or Exclude, Merge with next, Split at headings (when the scan found some), Clear audio (when there is audio).
- **Selection bar.** While something is selected it replaces the search row: "3 selected", primary button Narrate, ⋯ with Include and Exclude, and a clear button. Narrate skips excluded Chapters and says so. If a selected Chapter has audio, the button says "Narrate again"; which passages are made anew follows the rule in B.
- **Filter menu** next to the search field: All, Not narrated, Outdated, Failed, Excluded, Number gaps. An active filter shows on the button and in the footer ("12 of 2,010 chapters"), with a way to clear it. When a filtered Chapter changes state it leaves the list at once, except the open one, which stays until another is opened.
- **One number column at most.** Rows show no position number. With the Number gaps filter on, a row after a jump shows "Missing 1545–1551" or "Repeats 1545" in place of its state text.
- _Replaced by the review page of spec 024._ "Chapter numbers" in the Book menu turns on the Number gaps filter and opens today's gap review above the list, including Bulk Split and its undo. The focus moves into the review when it opens. Escape inside it closes it, clears its filter and returns the focus to the menu button; a dialog of the review uses Escape first.
- The list stays windowed and keeps the click, double click and modified-click rules of spec 016.

### E. Chapter page

- Order: tab strip, slim toolbar, text. The toolbar has the find button, one button (Narrate or Narrate again) and ⋯: Preview, Include or Exclude, Merge with next, Clear audio.
- Find opens a row under the toolbar with spec 011's regular-expression search, step buttons and "Split at all matches". Cmd/Ctrl+F opens it while the focus is in the Chapter column; Escape closes it.
- Previous and Next Chapter buttons are gone; the list and Alt+Up / Alt+Down move between Chapters. The keys do nothing in a text field and while a paragraph editor is open. Renaming the Chapter keeps an open paragraph editor and its text.
- The text is a centred column at most 720 px wide, without a card around each paragraph. Edit, delete and split buttons of a paragraph appear on hover and on keyboard focus, in one row beside the text that is no taller than a one-line paragraph. A hidden control never takes a click. After an edit, a delete or a split the focus stays at that place in the text. The title field looks like a heading. Editing itself changes in spec 020.
- **Player.** A 48 px bar at the bottom of the Chapter column, shown only when the Chapter has audio: play, position, scrubber, length, speed. It plays all Parts as one timeline. It says "Outdated" when the audio is older than the text or voice, and "Earlier audio" while a new narration runs or after it failed, because it then still holds the audio from before. It never starts by itself, also not when the position is moved after the end, and Play after the end starts at the first Part. When the audio is replaced or cleared it stops and never plays the old audio: it reloads when the Chapter's `audioVersion` changes, which is part of every audio address.
- A Preview tab keeps its own reader controls and does not show this bar.

### F. Bottom panel

- It spans the full window width. Collapsed it is one 30 px line and replaces the status bar: toggle, latest narration line ("Audio cleared." after a clear), "Problems 1", TTS state. It starts collapsed for a Book with no stored state.
- The voice, narrate and storage controls move out of it (B). Its tabs are Narration (the job line and the Narration Feed) and Problems. Spec 022 turns Narration into the Console.
- Height, Cmd/Ctrl+J, resizing and remembering stay as in spec 017.

### G. Books page

- A top bar with the product name, one Import button and a settings menu (gear) holding the language switch and the TTS state.
- The large drop zone is gone. A file dropped anywhere on the page is imported; while a file is dragged over it the page says so. A quiet line names the accepted formats, and the empty state explains the first import.
- Columns: Book, Language, Chapters, Narrated, Published, ⋯. The ⋯ menu holds Delete, with today's confirmation.
- Narrated and Published load per row after the list, from the existing endpoints. A slow or failed row shows "—" and does not block the page.

### H. Menus and popovers

All ⋯ menus follow the ARIA menu-button pattern: Enter, Space or Down opens, arrow keys move, Escape closes and returns focus. Destructive items are last and separated. Every icon-only button has a name and a tooltip.

## Server

`PATCH /api/studio/books/{id}/chapters` with `{ "ids": [...], "excluded": true }` changes many Chapters in one write of the manifest. Unknown ids fail the whole request with 400 and change nothing. Without it, excluding hundreds of Chapters would rewrite the manifest hundreds of times.

## Out of scope

The Tiptap editor, autosave, history and slash commands (020); reflow (021); Console sources and levels (022); reordering Chapters or paragraphs by dragging; AI features (rejected for cost); any Hosting change.

## Acceptance

- At 1440 x 900 with the panel collapsed, the Chapter column is at least 75 % of the window width and the text area at least 70 % of its height.
- At 1024 x 768 every action above can be reached and nothing is clipped or scrolls sideways.
- Every action available before this slice is still available, by mouse and by keyboard.
- The primary button matches the table in each state, including after a reload and when another tab changes the job.
- Excluding 500 selected Chapters is one request.
- Narrating outdated Chapters again, or a failed one, sends only the passages that changed or failed to the TTS service.
- With 2,010 Chapters the list scrolls and filters without a visible delay.
- Every place that shows a voice uses its label, and an older TTS service without the new fields still works.
- Narrating a Chapter again while its player is open never plays the old audio.

# Design reference (Google Stitch)

Mobile mockups for the Hosting PWA, generated in Google Stitch (project "Audiobook") with the **Nocturne Audio** design system: dark charcoal surfaces, one warm amber accent, Be Vietnam Pro, 48 px touch targets.

- [DESIGN.md](DESIGN.md): design tokens and rules (colors, typography, spacing, shapes, components). The source of truth for the UI theme.
- `screens/<name>/code.html`: the four mockups, with `screen.png` for `reader`. The HTML is a throwaway reference using the Tailwind CDN; do not ship it. Rebuild each screen as React components with the repo's Tailwind setup.

| Screen | Slice |
| :-- | :-- |
| `player` | 5 |
| `reader` | 5 |
| `library` | 5 |
| `resume-and-stale-device` | 6 (ADR-0004, Sleep Timer and resume banner) |

Pictures that showed titles, characters or covers of real books were removed: `library`, `player`, `resume-and-stale-device`, `studio/books`, `studio/books-home` and the four `studio/workspace*`. Run the app to see the screens as built. The notes below stay as the record of the design.

## Differences to fix when building

These are mockup mistakes, not requirements:

1. **Player:** there are no skip back/forward 15 s buttons; the left and right icons are a transcript and a grid. Use skip -15 s / +15 s next to play, put chapter list in the bottom handle, and keep the Sleep Timer chip.
2. **Library bottom navigation:** "Discover" has no feature in v1. Use Library, Reading, Downloads, Settings, as in the original brief.
3. **Library data:** the titles, author names, greeting and covers are placeholders, and real book covers appear only because the mockup generator invented them. No third-party cover art belongs in the repo's real UI.
4. **Reader:** the settings sheet and mini-player are both shown at once for illustration; in the app the sheet opens on "Aa" and covers the mini-player. The highlighted sentence and the dimmed already-read text are right.
5. **Resume banner:** the mockup blurs the banner behind the stale-device sheet. Build them as two separate states. The banner needs the **Last Interaction Place** as the primary action and the **Stopped Place** as the secondary one, per ADR-0004.
6. Missing from the mockups: sleep timer sheet with the fade and **Unattended Cap** notice, chapter sheet, offline download states, dictionary popup, empty and error states.

## Studio (desktop only)

Desktop mockups for the Studio, generated in the same Stitch project with the same Nocturne Audio tokens, at about 1440 px. Studio has no bottom navigation and no 48 px touch rule; use compact desktop density. Hosting stays mobile-first.

| Screen | Slice |
| :-- | :-- |
| `studio/books` (picture removed) | Books list |
| `studio/book-workspace` | Chapter list, editor, inspector (Metadata with Contributors and Credits, Narration, Export) |
| `studio/narration-feed` | Narration Feed over SSE (ADR-0006) |
| `studio/preview` | Read-only Preview (slice 12) |
| `studio/export-dialog` | Export EPUB tab (ADR-0007) |
| `studio/publish-dialog` | Publish tab (spec 004) |
| `studio/ide-workspace` | VS Code style workspace: editor tabs, bottom panel (Narration, Problems), flat Inspector tabs (specs 016 and 017) |
| `studio/workspace` (picture removed) | Workspace redesign: action bar, Chapter list, Chapter page, player (spec 019). Replaces `book-workspace` and `ide-workspace` |
| `studio/workspace-book-details` (picture removed) | Drawer with Book details, Publish and Export (spec 019). Replaces the Inspector |
| `studio/workspace-console` (picture removed) | Narration running, voice popover (spec 019), open Console (spec 022). Replaces `narration-feed` |
| `studio/workspace-slash-menu` (picture removed) | Slash commands in the Chapter editor (spec 020) |
| `studio/books-home` (picture removed) | Books page (spec 019). Replaces `books` |

### Differences to fix when building

These are mockup mistakes, not requirements:

1. **Placeholder data:** books, authors, covers, contributor names, the "Active Worker GPU-01 / vi-VN-Neural-Studio" footer and the Credits sample text are invented. No third-party cover art belongs in the repo's real UI.
2. **Chapter list:** it must be a windowed list (2,000+ rows); the footer "1-18 of 2,010" is a range readout, not pagination.
3. **Excluded Chapter** ("Mục Lục") is dimmed with an unchecked box and no duration: keep that.
4. **Narration Feed:** a failed chunk is shown above done ones for illustration; in the app chunks stay in narration order. Granularity is the chunk, per ADR-0006. The "Stop" button is **Pause** and **Resume** in the glossary; there is no separate stop.
5. **Books list:** "Published/Draft" and "older audio" chips need real data from Publish state and the stale-audio check.
6. **Preview:** the reader text is set in a serif face; use the reader's own font settings, not a new font. The Preview should list only real Chapters, with the excluded ones marked. The pause icon shows playing; the real Preview plays the narrated audio and is disabled for a Chapter with none.
7. **Export dialog:** the progress bar and the "Export EPUB" button are shown together for illustration. Build idle, running (button disabled, Cancel stays) and done states separately. The Publish tab is not designed yet.
8. **Publish tab:** the stale-audio banner is blocking (spec 004): the Publish button is disabled until every included Chapter is narrated and up to date. Export only warns (ADR-0007).
9. **Publish dialog states:** the mockup shows the blocking banner, an upload in progress and an enabled "Publish again" button at once. Build separate states: blocked (button disabled), ready, uploading (button disabled, "Cancel publishing" visible), done, failed and conflict. The "Replace the published book?" card is a confirm dialog opened by "Publish again" on a 409, not an inset panel. The background shows a Book header with "Narration Queue" and counts that belong to the workspace, not this dialog.

### Differences to fix when building the IDE workspace (`studio/ide-workspace`)

1. **Placeholder data:** the book, author, contributors, credits and "Nocturne Audio" text are invented. The voice name in the select is blurred in the mockup; show the real voice.
2. **Chapter list:** it stays the windowed list (spec 011); the mockup shows 13 rows. State dots are the narration state: amber narrated, blue running, red failed or stale, grey none.
3. **Tab strip:** italic title is the preview tab, the pin icon is a pinned tab, the headphone icon is a Preview tab of the same Chapter. A tab shows its close button on hover or when active; the chevron opens the overflow list.
4. **Language select** is clipped in the mockup; build it at normal height.
5. **Status bar:** "Studio ready" and "TTS reachable" come from the real status endpoints; "Ctrl+J panel" shows the platform's key (Cmd+J on macOS).
6. **Bottom panel:** the mockup draws the failed line above a done line for illustration; the feed keeps narration order (ADR-0006). The progress percentage is chapters done over chapters in the job.

### Differences to fix when building the workspace redesign (specs 019, 020 and 022)

The pictures were removed from the repository because they showed a real web novel; the mockups are in the Stitch project.

1. **Placeholder data:** the mockups use a real web novel as sample content. Do not copy any of it.
2. **Running and Outdated dots** look almost the same in the mockups. Make them differ in shape too (spec 019 D).
3. **Workspace primary button:** a Chapter is at 42 % while the button says "Narrate remaining". While a job runs the button is Pause.
4. **Player and "Narrate again"** show only for a Chapter that has audio. The Console mockup shows both for a Chapter that is being narrated for the first time.
5. **Selects** in the voice popover and the Console header are clipped; build them at normal height, without a "Voice:" prefix inside the field.
6. **Paragraph handle:** it opens the block menu only. Dragging paragraphs is not planned.
7. **Book details** saves by itself in the mockup; in spec 019 it keeps its Save button.
8. **Gemini** in the settings menu: do not build it. AI features were rejected for cost.
9. **Slash menu:** the description of `/split-chapter` is cut off; let it wrap.

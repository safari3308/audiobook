# Spec 016: Workspace tabs

Slice 15. Design: `docs/design/studio/ide-workspace`. Part 1 of 2 (the bottom panel is spec 017). Studio only, desktop only, no server change.

## Problem

Studio shows one Chapter at a time and Preview is a separate page, so moving between Chapters means losing your place. The Inspector's pill tabs look unlike the rest of an editor. The author wants the workspace to behave like VS Code.

## Behaviour

- **Tabs component.** One flat tab strip (about 35 px high, square corners, hairline separators, an amber 2 px line on the active tab, no filled pill) used by the editor tabs and the Inspector. It follows the ARIA tabs pattern: arrow keys move, Home and End jump, only the active tab is in the tab order.
- **Editor tabs.** Opening a Chapter opens it as a tab above the Chapter editor. A single click from the Chapter list opens a **preview tab** (italic title) that the next single click replaces. A double click on the list row, the first edit of a Chapter, or "Pin" makes the tab permanent. A pinned tab shows a pin icon.
- **Preview tab.** "Preview" opens a second tab for the same Chapter with a headphone icon. If one is open for that Chapter it is reused. Preview tabs follow the same replace rule only while unpinned.
- **Limits and overflow.** At most 12 tabs; opening more closes the oldest unpinned tab, and when all are pinned the new Chapter replaces the active unpinned one or is refused with a notice. Tabs that do not fit scroll; a chevron lists all open tabs.
- **Closing.** A close button on hover and on the active tab, middle click, and Alt+W close a tab. A context menu offers Close, Close others, Close all, Pin or Unpin. Closing the active tab activates its right neighbour, else the left; closing the last tab shows the empty state. Edits are saved as they happen, so closing never prompts.
- **Shortcuts.** Alt+Left and Alt+Right switch tabs. Cmd/Ctrl+W and Cmd/Ctrl+Tab are left to the browser.
- **Routing.** The URL still names the active tab (`/books/:id/chapters/:cid`, `/books/:id/preview/:cid`), so a link or reload opens that tab. The tab set lives in state, not in the URL.
- **Deleted or excluded Chapters.** A tab whose Chapter no longer exists closes itself; an excluded Chapter's tab is dimmed.
- **Inspector.** Metadata, Publish and Export use the same flat Tabs (Narration moves in spec 017; until then it stays as a fourth tab). The panels' contents do not change.
- **Remembered layout.** Per Book, `localStorage` keeps the open tabs (Chapter id, kind, pinned), the active one and the Inspector tab. On return they are restored, dropping Chapters that no longer exist. Storage that is unavailable or corrupt is ignored.

## Out of scope

The bottom panel, narration controls, Problems, status bar, split editors, drag to reorder tabs.

## Acceptance

- A single click on 30 different Chapters in a row leaves one open tab; 30 double clicks leave 12 and no error.
- Reloading `/books/:id/chapters/:cid` opens that Chapter as the active tab and restores the others for that Book.
- Keyboard-only use can reach, switch and close every tab.
- The Inspector tabs and editor tabs share one component and look.

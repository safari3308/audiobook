# Spec 017: Bottom panel

Slice 16. Design: `docs/design/studio/ide-workspace`. Part 2 of 2; needs spec 016's `Tabs`. Studio only, desktop only, no server change.

## Behaviour

- **Panel.** A docked panel under the centre column (the Chapter list and Inspector keep full height). Resizable by dragging its top edge (min 120 px, max 60 % of the column), collapsible, with maximize and close buttons. Cmd/Ctrl+J toggles it; the status bar shows the platform's key.
- **Narration tab.** Moves out of the Inspector: a header row with the Narrator voice select, speed slider, Preview voice, Save voice and Narrate all (or Pause and Resume while a job runs), then the job line ("Narrating 14 of 2010 chapters", percentage, progress bar) and the Narration Feed (spec 012) below. Errors such as an unreachable TTS service show in the header, not as a blocking card. The Inspector loses its Narration tab.
- **Problems tab.** Lists Chapters that need attention, each opening its Chapter (as a preview tab): failed narration, stale audio, and Chapter-number gaps (the existing gap review). A count badge shows on the tab; the panel opens to Problems only when the user asks.
- **Badges.** The Narration tab shows a dot while a job runs; Problems shows the count.
- **Status bar.** A 24 px bar: Studio ready, TTS reachable or not (from the existing status endpoints), and the panel key hint.
- **Remembered.** Panel height, open or closed, and the active panel tab are remembered per Book with spec 016's layout storage.

## Out of scope

A terminal, a Publish log tab (Publish progress stays in the Publish tab), dragging panels to other edges, new server endpoints.

## Acceptance

- The feed keeps scrolling to the newest entry unless the user scrolled up, and never grows without bound (spec 012's cap).
- Problems matches the data the Chapter list already shows; opening an item reaches its Chapter in one click.
- With the panel closed the editor uses the full column height and a running job is still visible through the tab dot and status bar.
- Keyboard use: Cmd/Ctrl+J toggles, the panel tabs follow the ARIA tabs pattern, the resize handle is operable with arrow keys.

## Revision (fix/studio-narration-panel-layout)

Changed behaviour after real use; the rest of this spec stands.

- **Default height 320 px** (was 260). The height is stored only once the author resizes (`null` until then), so the default applies to every Book that has none. Earlier versions wrote 260 on every mount, so a stored 260 reads as unset; any other stored height is kept as is.
- **Width.** The Narration tab scrolls vertically only. Every nested grid has a `minmax(0,1fr)` column, so a long passage can no longer stretch the panel. Feed text wraps and is clamped to two lines; "Narrating now" is clamped the same way.
- **Up next shows 1 chunk** (was 3).
- **Compact controls.** Voice, Speed, Preview, Save, the reason text and Narrate / Pause / Resume sit in one wrapping row; the job line is one wrapping line under it.
- **Status bar job button and Pause.** The job text is a button that opens the panel on the Narration tab (same focus rule as opening from the toolbar: focus goes to the tab when the panel was closed). While a job runs, "Pause narration" sits next to it; after the request focus goes to the panel toggle. The status bar still has no live region for the job: the panel's job line is the only announcer. The panel's open state and tab are never changed on load. If a job button had focus when the job ends, focus goes to the panel toggle; a failed Pause leaves focus on the Pause button.
- **Inline reasons.** The Narration tab shows "Narration is running" while a job runs and "All chapters are narrated" when nothing is pending, as visible text linked with `aria-describedby` to the disabled controls. The Narrate all button keeps its tooltip hint about skipping narrated chapters.
- Server restarts are unchanged: no job persistence and no new job state.

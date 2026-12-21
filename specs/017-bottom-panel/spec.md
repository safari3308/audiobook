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

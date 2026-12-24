# Spec 032: Player Bar While Listening

**State:** draft, written on 2026-12-24 and set aside for lack of time. Not approved, nothing is built. The author answers the open questions below first.

## Problem

On Hosting's listening page the player (`PlayerControls` in `ListenPage`) stands above the Chapter text. While the audio plays, the page follows the current Sentence and scrolls it to the middle of the screen, so the player soon leaves the screen. To pause, a Listener must scroll all the way back to the top of a long Chapter, which also stops the following.

Spec 006 asks for a player at the bottom of this screen, and `docs/design/DESIGN.md` describes a mini-player docked above the bottom navigation. The page was not built that way, so this is a gap, not a new idea.

## Goal

Pause and play are always one tap away while a Chapter is open, wherever the page is scrolled, and the text keeps as much of the screen as possible.

## Proposal

1. **A slim bar, always visible,** docked above the bottom navigation on the listening page: back 15 seconds, Play or Pause (48 px or larger), forward 30 seconds, the time left in the Chapter, and a thin line that shows the position.
2. **Everything else opens from the bar.** A tap on its free area opens a sheet with the full player of today: scrubber, previous and next Chapter, speed and Sleep Timer. The full player is no longer at the top of the page, so there is one player, not two.
3. **Using the bar does not stop the following.** Only scrolling the text by hand does, as today. "Jump to current" stays and sits above the bar.
4. **Errors, the resume banner and the "listening on another device" dialog stay reachable** without scrolling: a playback error shows in the bar, with the technical reason in the sheet.

## Rules for the build

- One `usePlayer` and one audio element, as now. The bar and the sheet only show its state; a sheet that opens or closes never reloads or restarts the audio.
- The last lines of the text can be scrolled clear of the bar. The bar respects `env(safe-area-inset-bottom)` and does not cover the dictionary panel, "Jump to current" or the dialogs, which are placed by fixed distances from the bottom today (`bottom-16`, `bottom-24`).
- The sheet closes with Escape, a tap outside and a close button, holds the keyboard focus while open and gives it back. Every button has a name; the bar is a labelled region.
- English and Vietnamese. Usable at a width of 320 px and with large system text.
- Studio's players do not change.

## Open questions

Each has a recommended answer, so "yes to all" is enough.

1. **Does the bar stay while the Listener scrolls down to read?** Recommended: yes, always. Hiding it would bring the same problem back.
2. **Is the bottom navigation (Library, Reading, Downloads, Settings) shown on this page?** Recommended: hide it here, because two bars take much of a phone's screen; "← Chapters" stays at the top. This changes a habit, so the author decides.
3. **Which buttons are in the bar?** Recommended: back 15 seconds, Play or Pause, forward 30 seconds. Previous and next Chapter only in the sheet, so that a wrong tap does not leave the Chapter.
4. **Does the bar go along to other pages (Library, Downloads)?** Recommended: not in this spec. Today the audio belongs to the listening page and stops when the Listener leaves it; carrying it along is a larger change to the player and to Progress.
5. **On a wide screen?** Recommended: the same bar, as wide as the text column.

## Out of scope

A player on other pages, cover pictures in the bar, new gestures, changes to speed or Sleep Timer.

## Acceptance

- In a long Chapter, after five minutes of following, one tap pauses, without scrolling, on an iPhone and on an Android phone.
- After that tap, Play goes on at the same place and the page still follows.
- With the sheet open and closed several times during playback, the audio does not stop or jump.
- The last Sentence of a Chapter can be read and tapped.
- Scrolling by hand still stops the following, and "Jump to current" is visible and not under the bar.
- The error line, the resume banner and the conflict dialog are visible with the page scrolled to the middle of a long Chapter.
- The bar and the sheet work by keyboard and have names for a screen reader, in both languages.

# Spec 032: Player Bar While Listening

**State:** approved by the author on 2026-12-26. Built in two pull requests; the acceptance list is not yet tried on an iPhone and an Android phone. `tasks.md` has the status.

## Problem

- On Hosting's listening page the player (`PlayerControls` in `ListenPage`) stands above the Chapter text. While the audio plays, the page follows the current Sentence, so the player soon leaves the screen. To pause, a Listener must scroll back to the top of a long Chapter, which also stops the following.
- The audio belongs to the listening page. Going back or to another tab stops it.
- Leaving the page while the audio plays does not save the place. Up to 15 seconds of Progress can be lost.

Spec 006 asks for a player at the bottom, and `docs/design/DESIGN.md` describes a mini-player docked above the bottom navigation.

## Goal

A Listener starts a Chapter once and keeps hearing it while using the rest of Hosting. Pause is always one tap away, and the text keeps as much of the screen as possible.

## A. The Listening Session

1. **There is at most one Listening Session:** the Chapter that is open for listening, with its audio, Progress and lock-screen controls. It belongs to the app, not to a page.
2. **Opening a Chapter starts its session.** Opening the Chapter that already is the session changes nothing: the audio goes on. Opening another Chapter saves the place in the old one, stops it and switches to the new one, which waits paused or plays as today.
3. **Looking at other pages does not touch the session,** also not the page of another Book.
4. **A session goes along to other pages once its audio has been played.** A Chapter that was only opened to read leaves no bar behind.
5. **At the end of a Chapter the session moves to the next one.** The listening page follows when it shows the session's Chapter. Any other page stays where it is.
6. **It ends** with ✕ on the bar, on sign-out, and when the app is closed or reloaded. Every end that the app controls saves the place first. ✕ counts as an interaction, like Pause.
7. Sleep Timer, Unattended Cap and lock-screen controls work on every page.
8. **Sleep Timer and pause reason.** ✕ and sign-out end a Sleep Timer and clear why the audio paused. Moving to the next Chapter keeps a running timer. Opening another Chapter by hand keeps a running timer and clears the old pause reason.
9. **Back after the session has moved on.** When the browser history leads back to a Chapter that this session has moved on from, the listening page shows the session's current Chapter instead, and the audio goes on. A link or a button that names that earlier Chapter switches to it. Going back to any other Chapter is opening it (rule 2).

## B. The player bar

1. **A slim bar docked above the bottom navigation,** as wide as the content column, with a thin line that shows the position. It never hides on scroll.

   | | On the session's listening page | On any other page |
   | :-- | :-- | :-- |
   | Shows | the time left in the Chapter | the titles of the Chapter and the Book |
   | Buttons | back 15 seconds, Play or Pause, forward 30 seconds | Play or Pause, ✕ |
   | A tap on the free area | opens the sheet | goes to the session's Chapter |

2. **The sheet** holds the full player of today: scrubber, previous and next Chapter, speed and Sleep Timer. The player at the top of the page goes away. The sheet stays open when the Chapter changes.
3. **Using the bar or the sheet does not stop the following.** Only scrolling the text by hand does, as today.
4. **Messages show on the bar, on every page:** a playback error (the technical reason is in the sheet; on other pages a tap leads to the Chapter), and why the audio paused (Sleep Timer or Unattended Cap).
5. **The question "You listened further on another device"** appears on every page. "Jump there" opens the listening page.
6. **The resume banner** stands directly above the bar, on the listening page only.
7. "Jump to current" stays and sits above the bar. "Look up words" stays at the top of the page (spec 035 replaces it).
8. The space beside what stands above the bar lets taps through to the text. With the navigation hidden, nothing of it shows or takes a tap in the safe area below the bar, and the dictionary panel ends at the bar.

## C. The bottom navigation hides while scrolling

Like the toolbars of phone browsers: scrolling down means reading, scrolling up means looking for something. Only the navigation (Library, Reading, Downloads, Settings) hides. The player bar then slides down into its place.

| What happens | Navigation |
| :-- | :-- |
| The Listener scrolls down 24 px | hides |
| The Listener scrolls up 24 px, anywhere in the page | shows |
| The page is at its top, or too short to scroll | always shows |
| Another page opens | shows |
| The page scrolls by itself to follow the audio | may hide, never shows |
| Keyboard focus moves into the navigation | shows, and stays while focus is there |
| A sheet, the dictionary or a question is open | stays as it is |

- The distance is counted in one direction and starts again when the direction changes, so a trembling finger changes nothing. The bounce at the ends of the page on iOS does not count.
- The rule is the same on all Hosting pages and screen widths.
- The bars slide; the text never moves because of it. The space kept free at the end of the page always fits both bars.
- With "reduce motion" the change has no animation.

## Rules for the build

- One audio element, as now (`listeningAudio`). Moving between pages, the bar and the sheet never reload or restart the audio.
- A new audio position redraws the bar and the current Sentence, not the page around them.
- The session follows the Listener's navigation, not a mismatch between address and session: moving on by itself must not reopen the old Chapter.
- The last lines of every page can be scrolled clear of the bars. Bars respect `env(safe-area-inset-bottom)` and never cover the dictionary panel, "Jump to current", the resume banner or the question about another device.
- The sheet closes with Escape, a tap outside and a close button, holds the keyboard focus while open and gives it back. Every button has a name and is at least 48 px; the bar is a labelled region.
- English and Vietnamese. Usable at a width of 320 px and with large system text.
- Studio's players do not change, including Preview, which shares `PlayerControls`.

## Out of scope

Cover pictures in the bar, swipe gestures, a queue of Books, bringing the bar back after a reload (spec 034 offers "Continue listening"), changes to speed or Sleep Timer.

## Acceptance

- In a long Chapter, after five minutes of following, one tap pauses without scrolling, on an iPhone and on an Android phone. Play goes on at the same place and the page still follows.
- Audio goes on without a gap while the Listener goes Back, opens every tab and another Book's page, and returns by the bar.
- A Chapter that ends while the Library is open is followed by the next one, and the Library stays open.
- ✕ stops the audio and removes the bar. Opening the Book again offers the place where it stopped, within one second.
- Opening another Chapter during playback saves the old place to the same precision.
- With the sheet opened and closed several times during playback, the audio does not stop or jump.
- Reading down hides the navigation, a short scroll up shows it, and following the audio for five minutes never makes it flicker or appear.
- The last Sentence of a Chapter can be read and tapped.
- A playback error, a Sleep Timer stop and the question about another device are visible on the Library page and in the middle of a long Chapter.
- Everything works by keyboard and has names for a screen reader, in both languages.

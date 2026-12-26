# Spec 034: Continue Listening, and Where the Listener Is

**State:** draft, written on 2026-12-24 and set aside for lack of time. Not approved, nothing is built. The author answers the open questions below first.

## Problem

- A Book's page on Hosting always says "Start listening" and always opens the first Chapter, also when the Listener is in the middle of the Book. The listening page then offers the saved place in a banner, but the button before it suggests that the place was lost.
- Nothing on the Book page or in its Chapter list says how far the Listener got. The Reading tab shows only the title of the Book.

Hosting already knows the place (Progress, spec 007). It is not shown.

Since spec 032 a Chapter that has been played stays on the player bar while the Listener looks at other pages. The problem above remains once that session has ended: after closing it, signing out or closing the app.

## Proposal

1. **The button says what it does.**

   | Progress of the Book | Button |
   | :-- | :-- |
   | none | Start listening |
   | a saved place | Continue listening |
   | at the end of the last Chapter | Listen again |

2. **"Continue listening" goes straight to the place and plays.** When the two saved places differ (Last Interaction Place and Stopped Place, for example after falling asleep), it opens the Chapter and asks with today's banner instead of guessing.
3. **The Book page shows the place** under the title: the Chapter's title and number, the time in it, and how much of the Book that is, with a thin line. For example "Chapter 12 of 80 · 3:20 · 15%".
4. **The Chapter list marks** the Chapter the Listener is in. A Book with thousands of Chapters opens with that Chapter in view, without moving the page away from its top; a link "Go to current Chapter" does it.
5. **The Reading tab** shows the same Chapter, time and share for each Book.

## Rules for the build

- The share is the length of all earlier Chapters plus the time in this one, divided by the length of the Book, all from the published manifest. No new data is stored.
- A place in a Chapter that was changed or left out later is resolved as in spec 007. When its Chapter is gone, the button says "Start listening" and no place is shown.
- Until Progress has loaded, the button keeps its place on the page and does not change under the Listener's finger. Without a network the place this device kept is used, with the same words.
- iOS plays only after a tap. The tap on "Continue listening" must count for the audio of the next page (one shared element, spec 006); when it does not, the player waits paused at the right place.
- The Book page never writes Progress by itself.
- With spec 033, a Chapter without audio counts no time, and the share is of the audio published so far.
- English and Vietnamese ("Nghe tiếp").

## Open questions

Each has a recommended answer, so "yes to all" is enough.

1. **Does "Continue listening" play at once?** Recommended: yes, that is what the words promise.
2. **Is reading without listening remembered too?** Today only audio moves Progress; someone who only reads has no place. Recommended: not in this spec. A Listener who reads sets a Bookmark (spec 035). Following the scrolled text needs its own place beside the two of today, so that reading ahead does not move the audio.
3. **Are finished Chapters marked in the list?** Recommended: no. Hosting knows only the current place, not what was heard, and everything before it would look finished after a jump.

## Out of scope

Listening statistics, history of places, a finished shelf, changes to how Progress is saved or how conflicts are asked.

## Acceptance

- A Listener who stopped in Chapter 12 opens the Book, sees "Continue listening" and the place, taps once and hears the audio from there, on an iPhone and on an Android phone.
- A Book never opened says "Start listening" and shows no place.
- After falling asleep, the two places are both offered, as today.
- Offline with a downloaded Chapter the page shows the device's own last place.
- The Book page of a Book with 2,000 Chapters opens as fast as before.

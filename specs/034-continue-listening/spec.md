# Spec 034: Continue Listening, and Where the Listener Is

**State:** decided by the author on 2026-12-27 and built in two pull requests; the author has used it and reported no problem.

## Problem

- A Book's page on Hosting always says "Start listening" and always opens the first Chapter, also when the Listener is in the middle of the Book. The listening page then offers the saved place in a banner, but the button before it suggests that the place was lost.
- Nothing on the Book page or in its Chapter list says how far the Listener got. The Reading tab shows only the title of the Book.

Hosting already knows the place (Progress, spec 007). It is not shown.

Since spec 032 a Chapter that has been played stays on the player bar while the Listener looks at other pages. The problem above remains once that session has ended: after closing it, signing out or closing the app.

Two more problems were found while the spec was checked against the code:

- **The Last Interaction Place is lost while the Listener sleeps.** When a Chapter ends and the next one starts by itself, the app saves its start as something the Listener did. After two Chapters nobody knows where they were still awake.
- **Offline, the device does not know the place.** It keeps only a place that has not been sent yet and forgets it once it is saved.

## A. Which place counts

1. **The place shown and played** comes from the Stopped Place and the Last Interaction Place:

   | The two places | What counts |
   | :-- | :-- |
   | at most 10 minutes of audio apart, across Chapters too | the Stopped Place |
   | further apart, for example after falling asleep | the Listener is asked; the pages show the Last Interaction Place |
   | only one is known, or the Chapter of the other is gone | the one that is left |

2. **Only the Listener moves the Last Interaction Place.** When the audio goes on to the next Chapter by itself, only the Stopped Place is saved. Previous and next Chapter, also on the lock screen, are something the Listener does, as today.
3. **Each device remembers the last places it knows of every Book:** the ones it saved and the ones the server told it. They are used when the server cannot be reached, and are forgotten on sign-out and when another Listener signs in.
4. **What is newest wins:** the running Listening Session of the Book, then a place that waits to be sent, then the server, then what the device remembers.
5. **The question about another device** offers both places of that device when they are more than 10 minutes apart, as the resume banner does. Otherwise "Jump there" goes to the Stopped Place. Without this, rule 2 would send the Listener back to an old place.

## B. The Book page

1. **The button says what it does,** and all three start the audio:

   | Progress of the Book | Button | What it does |
   | :-- | :-- | :-- |
   | none, or no Chapter of it is left | Start listening | plays the first Chapter from its start |
   | a place | Continue listening | plays from the place; when the Listener has to be asked, opens the Chapter with today's banner and waits |
   | within 5 seconds of the end of the last Chapter, with nothing to ask | Listen again | plays the first Chapter from its start |

2. **When the Listening Session is on this Book,** the page shows where the session is. The button opens the session's Chapter and plays if it was paused. The audio is not loaded again and does not jump. At the end of the last Chapter it is "Listen again". When the audio has played to the end of an earlier Chapter, as with the Sleep Timer set to the end of the Chapter, the button goes on with the next Chapter; playing that one again would start it from the beginning.
3. **The place stands under the title,** with a thin line: the Chapter's title, its number, the time in it and the share of the Book. For example "Chapter 12 of 80 · 3:20 · 15%".
4. **The Chapter list marks** the Chapter the Listener is in, in words as well as in colour. A link "Go to current Chapter" brings it into view; the page itself opens at its top.
5. A tap on a Chapter in the list works as today.

## C. The Reading tab

Each Book shows the same Chapter, time, share and words as its Book page. A tap does what the button there does.

- "Start listening" and "Listen again" from here go by the Book's page, which opens the first Chapter: the tab has no manifest to know it from.
- So that the tab works offline, the device keeps, beside the places of a Book, its title and where they are in it. Offline the tab lists the Books it can place this way, and the one listened to last.
- After 3 seconds without an answer the tab shows what the device knows, when it knows something. A later answer only adds the Books that were not listed.
- Online, a Book the server does not list yet, because its place waits to be sent or its first save is under way, is listed before the others.

## Rules for the build

- The share is the length of all earlier Chapters plus the time in this one, divided by the length of the Book, rounded down, from the published manifest.
- The Reading tab does not load manifests, which are megabytes for a long Book. Hosting adds to each record of `GET /api/progress` where its places are in the published Book. Nothing new is stored on Hosting, and the other Progress routes do not change.
- The pages place a Listener by Part and offset, clamped to the Part. When the audio starts, the place is resolved by Sentence as in spec 007, so after a republish the two can differ slightly.
- Until the place is known the button holds its space and cannot be tapped, for at most 3 seconds; then what the device remembers is used. After that, a late answer does not change the button.
- iOS plays only after a tap. The tap must count for the audio of the next page (one shared element, spec 006); when it does not, the player waits paused at the right place.
- A Chapter opened where the Listener already chose to be (the button, the Reading tab, a move inside the player) has no banner. When the server's record is then newer than what this device has seen, the question about another device opens at once: the audio is paused, the revision is not taken and nothing is saved until the Listener chooses (ADR-0004). Playing stays off while the question is open, from the button, the bar, the sheet and the lock screen.
- There is nothing to ask when the newer record was written by this device (the answer to its save was lost) while it still remembers a revision of the Book, so not after a sign-out, or holds exactly the places the Listener was shown.
- The device keeps, with the places of a record, its revision. A tap on remembered places takes it when nothing waits to be sent; looking takes nothing, and a place saved on the device keeps no revision with it.
- Unknown is not none. When the server did not answer, the device knows no place and it has saved or seen one of this Book before, the button still says "Start listening" but opens the first Chapter without playing, so the banner can offer the place.
- Showing the Book page or the Reading tab never writes Progress.
- The resume banner also appears offline, from what the device remembers.
- English and Vietnamese ("Nghe tiếp"). Usable at a width of 320 px, by keyboard and with a screen reader.

## Decisions on the open questions

1. "Continue listening" plays at once, and so do the other two buttons.
2. Reading without listening is not remembered; a Listener who reads sets a Bookmark (spec 035).
3. Finished Chapters are not marked. Hosting knows only the current place, not what was heard.

## Out of scope

Listening statistics, history of places, a finished shelf, how revisions and conflicts are decided. Chapters without audio come with spec 033; how they count is in its point 11.

## Acceptance

- A Listener who stopped in Chapter 12 opens the Book, sees "Continue listening" and the place, taps once and hears the audio from there, on an iPhone and on an Android phone. The same after the app was closed while it played.
- A Book never opened says "Start listening" and shows no place.
- After falling asleep and three more Chapters, both places are offered: where the Listener last touched the app and where the audio stopped.
- Offline with a downloaded Chapter the page shows the last place this device knows, and plays from it.
- With the player bar on this Book, the button leads to the Chapter and the audio has no gap.
- After the last Chapter has ended, "Listen again" starts the first one and no banner asks about the end.
- The Book page of a Book with 2,000 Chapters opens as fast as before, and the Reading tab loads no manifest.

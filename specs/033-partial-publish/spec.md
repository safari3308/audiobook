# Spec 033: Publish a Book in Steps, and Chapters Without Audio

**State:** the author decided the open questions on 2026-12-27, after the draft was checked against the code of specs 032, 034 and 035. Hosting (plan, PR 1), the choice per Chapter in the Studio (PR 2) and publishing in steps (PR 3) are built; T12 and T30 are the author's.

## Problem

1. **A long Book must be narrated completely before anyone can listen.** Publish refuses a Book while one included Chapter has no audio (specs 004 and 015). With thousands of Chapters narrating takes days, while nobody listens to all of it at once.
2. **A Chapter that is not narrated cannot be published.** "Exclude" means both "do not narrate" and "do not publish". A Listener therefore never sees a foreword, translator's note or other side matter, unless the author narrates it. The author wants the published Book to stay whole and to narrate only its content.

## What works today

- An author can exclude the Chapters without audio, publish, and later include, narrate and publish again. Only new files are uploaded (spec 004). Until then Listeners do not see that the rest of the Book exists.
- Export already offers excluded Chapters (spec 014).

## Goal

The author publishes a Book as soon as the first Chapters have audio and adds audio later in small steps. A published Chapter may be text only, for good or until its audio is ready. A Listener always sees which is which.

## Proposal

### In Studio

1. **One choice per Chapter instead of Exclude,** for one Chapter or many selected ones:

   | Choice | Narrated | Published |
   | :-- | :-- | :-- |
   | Narrate (as an included Chapter today) | yes | text, and audio once it is ready |
   | Text only (new) | no | text |
   | Leave out (as an excluded Chapter today) | no | no |

   Existing Books keep their meaning: included becomes Narrate, excluded becomes Leave out. Nothing appears on Hosting that was not there before.
2. **Publish needs one Chapter of the text with audio, not all of them.** Chapters that still wait for audio go out as text. The Publish tab says so before the click, for example "Audio for 120 of 2,000 Chapters. The others are published as text; publish again when more are narrated."
3. **Publishing again adds the new audio.** Files that Hosting has are not sent again, as today.
4. **Audio that no longer matches the text is still never published** (ADR-0007). Such a Chapter, and one that was published with audio and has none now, would lose its audio for Listeners. The Publish tab names these Chapters; the author narrates them again or confirms that they go out as text for now. Other Chapters without audio need no confirmation.
5. **Audio made with an earlier voice or speed is published when its text is unchanged,** with a notice that says how many Chapters this is. They stay "Outdated" in the Studio.
6. **"Replace" is asked only when Hosting holds something else** than what this Studio published last.

### On Hosting

7. **The Chapter list marks Chapters without audio:** "Text only" or "Audio later". The Book page shows how much audio there is so far.
8. **A Chapter without audio opens as a page to read,** with the same text settings, word lookup and Bookmarks, and without a player or a Sleep Timer of its own. Audio of another Chapter goes on, and the player bar keeps controlling that one. The text can be downloaded for offline use.
9. **When a Chapter ends, playback goes on with the next Chapter that has audio** and passes over Text only Chapters. At a Chapter whose audio comes later it stops and says that the audio ends here for now. Previous and next, also on the lock screen, go to the nearest Chapter with audio, past both kinds.
10. **Opening or reading a Chapter without audio does not change the saved listening place.**
11. **The place in the Book (spec 034)** counts Chapters without audio like this:

   | Case | What the pages do |
   | :-- | :-- |
   | "Start listening", "Listen again" | the first Chapter with audio |
   | audio of some Chapters comes later | the number of the Chapter and the time in it, without a share of the Book |
   | the end of the last Chapter with audio, nothing comes later | "Listen again" |
   | the same, but audio comes later | "The audio ends here for now", and "Listen again" |
   | the end of a Chapter, and a later one has audio, also after a new publish | "Continue listening" goes on with that Chapter |
   | no Chapter with audio is left | no button |

12. **A Chapter downloaded as text whose audio has arrived** says "Audio available"; a tap downloads the audio. Nothing is downloaded by itself.

## What the build has to touch

- **Published manifest:** Hosting refuses a Chapter without Parts today (`validate` in `internal/library/types.go`). Such a Chapter becomes valid, with a field that says whether audio is planned. Manifests without the field keep working.
- **Order of updates:** Hosting first, then Studio. A Studio that publishes such a Chapter to an older Hosting must say "update Hosting", not show a bare 400.
- **Readiness** (spec 015) counts Chapters with audio, waiting, Text only and blocked, and stays the same rule as `Prepare`. The file limit counts one file for a Chapter without audio; it can be reached later, when the audio is added, so the forecast for the whole Book stays visible from the start.
- **The Book folder** keeps `excluded` and gets `textOnly`. Text only sets both, so an older Studio reads it as Leave out and publishes nothing by mistake. When an older Studio saves the Book, the choice becomes Leave out (ADR-0013).
- **Readers already open or stored offline** hold an older page and manifest. They must not fail on a Chapter without Parts more than showing it without audio, and an updated Book must reach a phone that has downloads.
- **Preview** shows the same marks as Hosting. **Export** contains Narrate and Text only Chapters; its option covers Leave out.
- **Progress** has a Part and an offset in every place (ADR-0004). A saved place in a Chapter that lost its audio opens that Chapter's text at the Sentence.
- The check of front pages at import (spec 025) proposes Leave out for contents lists and information pages, and Text only for a page that also holds real text, such as a foreword. That one stays unticked, as today.

## Decisions on the open questions

1. Chapters that wait for audio go out as text.
2. One choice with three values.
3. Chapters excluded today become Leave out.
4. Playback passes over Text only Chapters.
5. Audio of an earlier voice or speed stays published while its text is unchanged. ADR-0007 forbids only audio that does not match its text; specs 004 and 018 were stricter.
6. Studio does not publish by itself after a narration.
7. No "replace" question when Hosting holds what this Studio published last.
8. A Chapter that would lose its published audio needs a confirmation, so correcting a typo does not silently take audio away.
9. No share of the Book while audio is missing: 10 of 2,000 Chapters would otherwise read as 100%.
10. Reading a Chapter without audio does not end the running Listening Session.
11. New audio for a downloaded text is offered, not fetched.

## Out of scope

Notices to Listeners about new Chapters, automatic or scheduled publishing, publishing single Chapters without their Book, saving a reading place for text, making audio on the phone (`docs/ideas/on-device-speech.md`).

## Acceptance

- A Book of 2,000 Chapters with audio for the first 10 is published. A Listener sees all Chapters, listens to 10 and reads the others.
- After 10 more are narrated, publishing sends only the new files, and a Listener's saved place is unchanged.
- A foreword set to Text only is readable on Hosting, is never narrated, and does not stop the audio on a locked phone.
- A Book published before this spec, and one published by an older Studio, look and play as before.
- A Chapter with changed text and old audio is never published with that audio.
- An older Hosting gives a clear message in Studio and keeps the Book it has.
- An open or installed reader from before the update does not break on an updated Book.
- After a typo is corrected in a published Chapter, publishing names that Chapter and sends nothing until the author narrates it or confirms.
- After the voice changed, 10 more Chapters are narrated and published; the earlier ones keep their audio.
- Audio of Chapter 3 goes on while the Listener reads a Text only foreword.
- A Listener who heard all 10 Chapters sees that the audio ends there for now. After the next publish one tap plays Chapter 11.
- A Chapter downloaded as text offers its audio after the next publish and then plays offline.
- Everything works by keyboard and in English and Vietnamese.

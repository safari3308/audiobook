# Spec 033: Publish a Book in Steps, and Chapters Without Audio

**State:** draft, written on 2026-12-24 and set aside for lack of time. Not approved, nothing is built. The author answers the open questions below first.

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
4. **Audio that no longer matches the text is still never published** (ADR-0007). Such a Chapter is named, and the author narrates it again or publishes it as text for now.

### On Hosting

5. **The Chapter list marks Chapters without audio:** "Text only" or "Audio later". The Book page shows how much audio there is so far.
6. **A Chapter without audio opens as a page to read,** with the same text settings and word lookup, and without a player or a Sleep Timer. Its text can be downloaded for offline use.
7. **When a Chapter ends, playback goes on with the next Chapter that has audio** and passes over Text only Chapters. At a Chapter whose audio comes later it stops and says that the audio ends here for now.
8. **Opening or reading a Chapter without audio does not change the saved listening place.**

## What the build has to touch

- **Published manifest:** Hosting refuses a Chapter without Parts today (`validate` in `internal/library/types.go`). Such a Chapter becomes valid, with a field that says whether audio is planned. Manifests without the field keep working.
- **Order of updates:** Hosting first, then Studio. A Studio that publishes such a Chapter to an older Hosting must say "update Hosting", not show a bare 400.
- **Readiness** (spec 015) counts Chapters with audio, waiting, Text only and blocked, and stays the same rule as `Prepare`. The file limit counts one file for a Chapter without audio; it can be reached later, when the audio is added, so the forecast for the whole Book stays visible from the start.
- **The Book folder** keeps the choice so that a Backup and an older Studio can still read it; decide the format before the build.
- **Readers already open or stored offline** hold an older page and manifest. They must not fail on a Chapter without Parts more than showing it without audio, and an updated Book must reach a phone that has downloads.
- **Preview** shows the same marks as Hosting. **Export** contains Narrate and Text only Chapters; its option covers Leave out.
- **Progress** has a Part and an offset in every place (ADR-0004). A saved place in a Chapter that lost its audio opens that Chapter's text at the Sentence.
- The check of front pages at import (spec 025) proposes Text only for side matter and Leave out for contents lists and link pages.
- `GLOSSARY.md`: the terms for the three choices, and the change of **Chapter**, once the questions are answered.

## Open questions

Each has a recommended answer, so "yes to all" is enough.

1. **Do Chapters that wait for audio go out as text, or stay hidden until they have audio?** Recommended: as text. The Book is whole, and a Listener can read ahead.
2. **One choice with three values, as in the table?** Recommended: yes. Two switches ("narrate", "publish") would allow a Chapter that is narrated but never published, which nobody needs.
3. **What happens to Chapters excluded today?** Recommended: they become Leave out, so advertisement and contents pages do not appear by themselves. The author changes the wanted ones to Text only, many at once.
4. **Does playback pass over Text only Chapters?** Recommended: yes, so a note between two Chapters does not stop the audio while the phone is locked.
5. **May earlier audio stay published after the narrator voice of the Book changed, when its text is unchanged?** Recommended: yes, with a notice. Otherwise a new voice in the middle of a long Book blocks every step until all of it is narrated again. This loosens today's rule, so ADR-0007 and spec 018 need a look first.
6. **Does Studio publish by itself after each narration?** Recommended: not in this spec. One click is enough, and publishing stays the author's decision.
7. **Must the author confirm "replace" at every step?** Recommended: no, when Hosting still holds what this Studio published last. The question stays when it holds something else.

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
- Everything works by keyboard and in English and Vietnamese.

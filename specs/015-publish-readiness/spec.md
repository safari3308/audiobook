# Spec 015: Publish readiness

Spec 033 changes what is counted: `included` and `ready` count the Chapters set to Narrate, `textOnly` those published without audio, and `narratedText` the Chapters of the text set to Narrate, of which Publish needs one.

Slice 14 of the roadmap. Follows the Publish dialog design in `docs/design/studio/publish-dialog`.

## Problem

Publish (spec 004) refuses a Book whose included Chapters are not all narrated and up to date, but the author only learns that after clicking Publish, from a single error string. With thousands of Chapters the author needs to see, before publishing, how many Chapters are ready and which are not.

## Behaviour

- `GET /api/studio/books/{id}/publish/readiness` returns `{included, ready, notReady:[{id,title,state}], files, maxFiles, overLimit}`. `included` counts Chapters not excluded; `ready` counts those whose audio is up to date; `notReady` lists the rest in Book order with their narration state (`none`, `stale`, `failed`, `running`). A Chapter with state `ready` but no usable record counts as not ready, the same rule Publish applies.
- The list is capped at 200 entries; `notReady` is complete in count through `included - ready`.
- `files` is how many files the Book needs on Hosting: the cover, one text file per included Chapter, and an audio and a timing file per Part. A Chapter that is not ready counts as one Part, the least it can have, so while a Book is being narrated `files` is a lower bound. `overLimit` is `files` when that is over `maxFiles`, `size` when long titles make the commit request too large (spec 004, "Size limits"), and otherwise empty. The Publish tab then shows an alert and disables Publish, also when no Chapter is narrated yet.
- The Publish tab shows "N of M included Chapters are narrated and ready". When some are not ready it shows a warning listing the first Chapters, each opening that Chapter, and the Publish button is disabled with the reason. Publish still blocks on stale audio (ADR-0007); this only tells the author earlier.
- The Publish tab shows when the Book was last published (already returned as `publishedAt`).
- With no Chapters included, readiness reports 0 of 0 and Publish stays disabled.

## Out of scope

An upload size estimate (needs hashing every file), narrating from the warning, changes to the Publish job itself.

## Acceptance

- Readiness matches what `Prepare` accepts: Publish succeeds exactly when `notReady` is empty, `included > 0` and `overLimit` is empty.
- Studio without a Hosting target registers no readiness route.

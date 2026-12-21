# Spec 015: Publish readiness

Slice 14 of the roadmap. Follows the Publish dialog design in `docs/design/studio/publish-dialog`.

## Problem

Publish (spec 004) refuses a Book whose included Chapters are not all narrated and up to date, but the author only learns that after clicking Publish, from a single error string. With thousands of Chapters the author needs to see, before publishing, how many Chapters are ready and which are not.

## Behaviour

- `GET /api/studio/books/{id}/publish/readiness` returns `{included, ready, notReady:[{id,title,state}]}`. `included` counts Chapters not excluded; `ready` counts those whose audio is up to date; `notReady` lists the rest in Book order with their narration state (`none`, `stale`, `failed`, `running`). A Chapter with state `ready` but no usable record counts as not ready, the same rule Publish applies.
- The list is capped at 200 entries; `notReady` is complete in count through `included - ready`.
- The Publish tab shows "N of M included Chapters are narrated and ready". When some are not ready it shows a warning listing the first Chapters, each opening that Chapter, and the Publish button is disabled with the reason. Publish still blocks on stale audio (ADR-0007); this only tells the author earlier.
- The Publish tab shows when the Book was last published (already returned as `publishedAt`).
- With no Chapters included, readiness reports 0 of 0 and Publish stays disabled.

## Out of scope

An upload size estimate (needs hashing every file), narrating from the warning, changes to the Publish job itself.

## Acceptance

- Readiness matches what `Prepare` accepts: Publish succeeds exactly when `notReady` is empty and `included > 0`.
- Studio without a Hosting target registers no readiness route.

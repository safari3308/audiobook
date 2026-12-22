# Plan 025

1. **Introduction (Go).** `ChapterMeta` gets an optional kind and an "edited by hand" flag. A pure function writes the text from the manifest; saving the Book details rewrites the Chapter in the same step when it is not edited by hand. Its text hash then makes the audio Outdated without new code.
2. **Guards (Go).** Split, Merge, scan and Export know the kind. `Store.DeleteChapter` writes the manifest first, then removes the files with `removeChapterFiles`.
3. **Front pages (Go).** A pure function next to the one of spec 024 returns the pages to exclude and the details found.
4. **Published manifest (Go).** `library.Manifest` gets `contributors` and `credits` with `omitempty`; `publish.Prepare` fills them; `ValidateManifest` checks lengths and roles.
5. **Studio web.** Introduction row and page note, "Add Introduction", Delete Chapter, the Front pages section of the review.
6. **Hosting web.** "About this Book" on `ListenBookPage`; the role names are shared with `BookMetadataForm`.
7. i18n and vi strings, glossary, roadmap, publish between an old and a new pair, phone-width check.

## Decisions

- **The Introduction is a Chapter.** Player, offline copies, Progress, Preview and Publish work unchanged. Rejected: a separate audio file, which needs new package rules and player code on Hosting.
- **Existing Books are not changed.** Adding it by itself would make a finished Book "not ready to publish".
- **The Narrator Voice is named only by a readable name.** An id such as "xiaoao" sounds wrong when spoken. Changing the voice makes all audio Outdated anyway, so this adds no extra work.
- **Found details are never applied by themselves.** Front pages of converted files often name the wrong person.
- **Optional manifest fields, no version number.** Old packages stay valid.

## Risks

- `docs/adr/0002` describes the package; add the two fields there.
- The front page can sit inside the first real Chapter. Spec 024 splits it off first; the front page rules run on the result shown in the review.
- Publishing a Book with more than about 660 Chapters fails today because of the 2,000-file and 1 MB request limits. That is a separate fix; this slice adds one more Chapter and does not change the limits.

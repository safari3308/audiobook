# Plan 021

1. **Rules (Go, tests first).** A pure function in `internal/book` gets the Sentences of a paragraph and returns the break positions (spec B).
2. **Store.** Preview reads the Chapters. Apply checks all versions first, writes the snapshot, then the Chapters, following the order and crash rules of Bulk Split. Ids are assigned by `reindex`; because they depend on the text and the Chapter-wide position only, they stay the same and Progress of Listeners is not lost.
3. **API** with the 409 and 400 answers, and the guards against a running Narration Job and Publish.
4. **Preview page (web).** Reuse the page, windowed lists and history entry of the review in spec 024. Fetching lives in a hook.
5. **Commands:** Book menu, Chapter menu, `/reflow`.
6. i18n and vi strings, glossary, roadmap, real check on a copy of a large Book.

## Decisions

- **Sentence starts decide what dialogue is.** `SplitSentences` already ends a Sentence after a closing quotation mark, so a speech and the words after it are separate Sentences. Rule 3 joins them again.
- **Measured before writing.** A prototype of the rules on the long paragraphs of the test Book gave 96,930 paragraphs from 1,660: median 175 characters, 95 % at most 429, 351 longer than 600 (long speeches, or 209 paragraphs with an odd number of straight quotation marks). All Sentences were kept. A sample read well.
- **Audio becomes Outdated.** `TextHash` includes the paragraph ends, and the pauses really change. Rejected: hiding the change, which would leave audio and text that do not match. This is why Chapters with audio start unticked.
- **Breaks can be taken out, not added, in the preview.** Adding one is a press of Enter in the editor.
- **One snapshot, not one per Chapter.** Versions already hold the older texts per Chapter.
- **After spec 023.** Formatting is stored with each Sentence, so it moves along without extra code.

## Risks

- Fixed lengths may not suit every Book. Change them only with measurements on several Books.
- The answer of the preview for a large Book is big; send break positions, not text, and load a Chapter's text when it is shown.

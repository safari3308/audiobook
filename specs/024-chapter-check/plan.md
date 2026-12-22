# Plan 024

1. **Finding (Go, tests first).** A pure function in `internal/book` gets the Chapter titles, their text and the pattern, and returns the matches with tick and reason (spec C). `Store.Scan` reads the Chapters and calls it.
2. **Cutting (Go).** `planSplit` works on positions (paragraph, character, heading end) instead of paragraph indexes; an index is position 0. A cut inside a paragraph makes both halves with `buildParagraph`. `openChapter` keeps the rule for whole paragraphs.
3. **Undo (Go).** `undoEntry` also keeps the old title and Exclude state and the ones the split set, so Undo can tell whether the author changed them. A snapshot written before this slice still works.
4. **API.** Extend the two endpoints and the text check with 409.
5. **Review (web).** `useGapReview` gets ticks, titles and heading ends; the before and after lists are a pure function in `web/src/lib`. `GapPanel` becomes the review page, with windowed lists.
6. **Notice (web).** Runs once per Book and browser, after the Chapter list is shown.
7. i18n and vi strings, glossary, roadmap, real-browser check with one sample per case.

## Decisions

- **Sentence starts, not every occurrence.** On the 2,010-Chapter Book used for testing, the mentions in running text ("chương 49") were all inside a Sentence, so this keeps them out without a special list.
- **"Already has a Chapter" is the main guard against contents lists.** The 200-character rule is needed only when the whole Book is one Chapter, where the numbers have no Chapters yet.
- **Checked when the Book is opened, not in the import.** One path covers new and existing Books, and import stays as fast as it is. Rejected: storing the result in the Book, which would go stale with every edit.
- **The answer to the notice is per browser.** Like the number pattern; losing it only shows the notice again.
- **A long heading is cut after the number, not guessed.** A wrong guess would move story text into a title without the author noticing.
- **Split at headings opens the review.** The row command used to split at once with no look at the matches; now nothing is cut that the author has not seen.
- **A mark for the opening pages.** The manifest remembers in an optional field that a review excluded the first Chapter (`openingPages`), because Exclude alone does not say who chose it. Only the Studio uses it, and a change by hand clears it. Rejected: including every new Chapter, which would narrate what the author left out.
- **Choices are found by text, not by position.** Positions move with every edit and split. Rejected: asking the server to keep the choices, which would go stale the same way.
- **Undo skips instead of merging edits.** Putting later edits into the restored text could guess wrong; the Chapters stay as they are and are counted.
- **No editing under a cut.** Split and Undo wait while a paragraph editor is open, because the typed text would lose its paragraph.

## Measured

A Book with 2,010 Chapters and 56 MB of Chapter JSON, warm disk, on a laptop: the check takes 0.62 to 0.65 s after the list is shown. Reading a Chapter takes 2.6 ms (median) without it and 2.8 ms during it (99th percentile 4.2 ms, longest 22 ms). A cold disk was not measured. Files are read one after another; no cache was needed.

## Risks

- A cut inside a paragraph rebuilds its Sentences, so audio of the Chapter becomes outdated. That already happens with any Split.
- A scan reads every Chapter file. If it takes too long on a cold disk, read files in parallel; do not add a cache.
- Spec 020 replaces the paragraph list but not this review; both use the same server Split.

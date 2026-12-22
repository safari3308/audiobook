# Spec 024: Chapter check after import

Studio only. Built after spec 019 and before spec 020, although its number is higher: 020 to 023 were already assigned. It extends the gap review of the workspace (Gap and Bulk Split in the glossary). The Book package contract does not change.

## Why

A source file does not always mark its Chapters. The import then puts the cover text and Chapter 1 together, or several Chapters into one, and the Chapter numbers no longer match the book. Bulk Split repairs this only when a numbered Chapter stands right before a Gap. It misses:

1. opening pages joined with the first Chapters, because that Chapter has no number in its title
2. several Chapters inside the last one, because no number follows it
3. a whole Book in one Chapter, because there is no Gap and the scan button stays disabled
4. a heading inside a paragraph, because only paragraph starts are searched and a Split can only start at a paragraph

The author also has no hint that anything is wrong, and cannot leave out a single false match.

## Behaviour

### A. The notice

- When a Book is opened and this browser has no stored answer for it, Studio looks through every Chapter for hidden headings. This covers a new import and Books imported earlier. It does not delay the page.
- If at least one suggestion is ticked (C), one line shows above the Chapter list: "12 chapters may be joined to others. Review · Dismiss". Otherwise nothing shows.
- While the notice is unanswered, a change of the Chapters runs the check again. A failed check stays silent; the review shows the error.
- Dismiss, or a finished split, stores the answer for that Book in the browser, like the number pattern today. Studio never splits by itself.
- "Chapter numbers" in the Book's ⋯ menu opens the same review at any time, also when nothing was found and when there is no Gap. It no longer turns on the Number gaps filter, which stays in the filter menu. "Split at headings (2)…" in a Chapter's ⋯ menu opens the review at that Chapter instead of splitting at once.

### B. The review

A page in place of the list and the Chapter, at full width, with a Back button. It has its own entry in the browser history: Back, Escape and the browser's Back close it, Forward and a reload show it again. An open paragraph editor stays open behind it, and no shortcut acts on the hidden Chapter or its tabs. Leaving the Book, opening another Chapter or reloading asks first when a typed paragraph would be lost.

Ticks, heading ends, a typed title and Exclude are kept in this browser tab until the split. A choice belongs to the text it was made on: it is found again by the heading and the text next to it, so an edit elsewhere does not lose it. When the paragraph itself changed, the end of its heading is proposed anew. A heading the author unticked stays unticked after a split.

- **Top:** the pattern field, a Search button, "Found 14, 12 selected", and Undo last split when there is one. An invalid pattern is explained next to the field and changes nothing. A pattern is stored only after a search the author started succeeded. More than 50,000 matches are refused with a request for a narrower pattern.
- **Left, headings found:** grouped by the Chapter that holds them. Each row has a checkbox, the proposed title, the text just before and after the cut, and a reason when it is not ticked. A click shows the place in its paragraph. Each group has a checkbox for all its rows.
- **Right, result:** the Chapters around each change and around each wrong number, before and after. It follows every tick and title change at once and marks numbers that are still missing or repeated.
- **Bottom:** "Creates 12 new chapters", a note when Chapters with audio become outdated, and the button "Split 12 chapters". It asks for confirmation, as Undo does. It is disabled with a visible reason while nothing is ticked, the title of the first Chapter is empty, a Narration Job runs, or a paragraph is being edited.
- After the split the review stays open, searches again and offers Undo.

### C. What is found and what is ticked

The pattern is tried at the start of every Sentence, including those of the first paragraph; the heading the Chapter already opens with is not a match. The default pattern becomes `^(?:(?:Chương|Chapter)\s+(\d+)|Hồi\s+(\d+)\s*(?:[:.\-–—]\B|$))`. "Hồi 12 tuổi" means "at the age of 12", so Hồi counts only when punctuation or the end of the paragraph follows its number. A pattern the author saved is kept.

A match inside a Sentence is listed only when its number has no Chapter yet and fits between the numbers around it. This finds headings glued to the previous text without punctuation.

| Match | Ticked | Reason shown |
| :-- | :-- | :-- |
| Start of a paragraph or Sentence, number fits the order and has no Chapter yet | yes | |
| Inside a Sentence, number missing and fits | no | Inside a sentence |
| Number already has its own Chapter | no | Chapter 5 already exists |
| Three or more matches in a row with less than 200 characters between them | no | Looks like a table of contents |
| Number out of order, or no number | no | Number out of order |
| The Sentence goes on in small letters after the number, in a paragraph that is not a short heading | no | Looks like running text |

"Fits" means greater than the number before it and smaller than the next one in the Book. When there is no number before or after, that side is open. When several rows apply, a contents list wins, then "already exists", then "out of order", then "running text": a number that has a Chapter is always out of order too, and the more precise reason helps more.

- The heading a Chapter opens with may stand below its title: when only headings without a number come before it ("The Boy", "Chapter 1"), it is no match either.
- A contents list ends where the numbers start over near its end, so the real first Chapter right after a list is still ticked.
- Among the remaining matches the longest rising sequence is ticked, and matches that look like headings count more. One stray number therefore cannot hide the Chapters after it.
- A number in the first Chapter's title gives way when that Chapter holds the real heading with this number further down.

### D. Titles

- A heading alone in its paragraph follows today's Split rule. "Alone" means a paragraph of at most 80 characters that is one Sentence, or a number with its title ("Chương 5. Tắm thuốc").
- A heading with text after it in the same paragraph has no reliable end: in "Chương 5: Tắm thuốc Thạch Hạo đứng dậy" nothing says where the title stops. If the Sentence is at most 80 characters, all of it is the heading. Otherwise the heading is only the matched part ("Chương 5") and the rest stays as body text.
- The author can change where the heading ends by clicking a word in the shown paragraph. The title follows. Only the first Chapter's title is typed.
- When two ticked headings stand in one Sentence, the first ends where the second starts.
- A separator after the heading (":" or "-") stays in the heading paragraph and is left out of the title.
- No text is lost: the paragraphs after a split, joined together, are the text from before. Only the space at a cut may go. Sentences that no cut touches keep their exact text and are not cleaned again.

### E. Opening pages

- When the first Chapter has text before its first ticked heading, that text stays as the first Chapter. The review proposes the title "Phần mở đầu" (Vietnamese Books) or "Front matter" and a ticked **Exclude**; the author can change both.
- The title is proposed only when the present one is the Book title, the file name, or a number that one of the new Chapters takes. Any other title stays.
- A first Chapter that itself opens with a heading holds Chapter 1, not opening pages: Exclude is not proposed, and its heading is proposed as the title only over the Book title or the file name. A first Chapter with a number of its own that no new Chapter takes is left alone.
- Chapters split out of the first Chapter are narrated when its Exclude comes from this proposal, also in a later round. When the author excluded a Chapter by hand, its new Chapters stay excluded, and the result says how many will not be narrated.

### F. Undo

Undo last split also brings back the title and the Exclude state that a split changed, unless the author changed them afterwards. Its other rules stay: a Chapter whose structure changed since is left alone and counted. Undo is available until the next Bulk Split and survives a restart.

A Chapter whose text is no longer spread as the split left it (edited, split again, merged, removed) counts as changed: Undo never loses or repeats text. This also holds for snapshots made before this slice.

## Server

- `POST /api/studio/books/{id}/scan` takes `{pattern}` and answers every match with its Chapter, paragraph, character position, number, matched text, proposed heading end, ticked or not, and reason. The rules of C live here, in one pure function.
- `POST /api/studio/books/{id}/split-bulk` accepts cuts at a character position with the heading end, and an optional title and Exclude for the first Chapter. Each cut carries the matched text. It also carries a hash of its paragraph. If the Chapter no longer has that text there, or the paragraph differs from the one shown, the request answers 409 and changes nothing. All cuts of a request are applied or none.
- Cuts by paragraph index keep working for "Split at all matches".

## Known limits

- Numbers are read for the whole Book. When they start over in every volume, only the first volume is ticked; the headings of the others are listed as "Number out of order" and can be ticked by hand, a Chapter at a time.
- "Hồi 10 - 12 tuổi" (a range with spaces around the dash) is still taken for a heading.
- Outside the review, the browser's Back, a click on another Chapter and the tab shortcuts still drop a typed paragraph without a question, as before this slice. So does going back several pages at once from the review.

## Out of scope

Splitting automatically at import; AI; merging Chapters that were cut too often; recognising headings without a number; repeating the choice on a new import of the same file.

## Acceptance

- Each of the four missed cases above, as a sample file, is repaired from the notice in one review and gives consecutive numbers.
- A Book with a contents Chapter listing 2,009 titles and all its Chapters in place shows no notice.
- "xem lại chương 49" in running text is never ticked.
- A property test with random cuts shows that no word is lost or changed, and that Undo restores the Book exactly.
- The first check of a Book with 2,010 Chapters does not block opening it or reading a Chapter; its duration is measured and written in the PR.
- The review works by keyboard alone and at 1024 px without sideways scrolling.

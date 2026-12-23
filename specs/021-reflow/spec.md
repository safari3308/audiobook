# Spec 021: Reflow long paragraphs

Studio only. Built after specs 020 (editor, Versions) and 023 (rich text). The Book package contract does not change.

## Why

Some sources lose their paragraph breaks. In the 2,010-Chapter Book used for testing, 1,660 paragraphs are longer than 600 characters. They hold 191,583 of its 239,387 Sentences, and the longest has 28,629 characters: whole Chapters stand in one block. Such text is hard to read on a phone, hard to edit, and narrated without the pauses that paragraphs give.

## Behaviour

### A. Where it is offered

- **"Reflow long paragraphs…"** in the Book's ⋯ menu covers all Chapters. The same command in a Chapter's ⋯ menu and as `/reflow` in the editor covers one Chapter.
- It is disabled with a visible reason when no paragraph is long, or while a Narration Job or a Publish runs.
- Studio never reflows by itself, neither at import nor later.
- Everything typed is saved first, as for other commands on a Chapter or Book (spec 020).

### B. The rules

Only paragraphs of kind text with more than 600 characters are touched. Headings, quotes and scene breaks stay as they are. Breaks are only put between two Sentences. No word, character, Sentence or formatting changes, and existing paragraph breaks are never removed.

1. **Dialogue starts a paragraph.** A Sentence that begins with an opening quotation mark (`"`, `“`, `«`), or with a dash and a space, starts a new one.
2. **A speech stays whole.** Sentences up to the closing quotation mark stay together. A missing closing mark ends its effect after 1,500 characters, so one mistake cannot hold back the rest.
3. **Who speaks stays with the speech.** One Sentence of at most 100 characters right after the speech stays in its paragraph: `"Anh về rồi à?" Lan hỏi nhỏ.` The Sentence after that starts a new paragraph.
4. **Narration is cut by length.** A paragraph ends once it has 300 characters, and before a Sentence that would take it over 500. A single longer Sentence stays whole.

A quotation mark inside a Sentence does not start a paragraph. The lengths are fixed and not settings.

### C. The preview

A page in place of the list and the Chapter, with its own entry in the browser history, like the review of spec 024.

- **Top:** "1,660 long paragraphs in 1,660 chapters become 96,930".
- **Left:** the Chapters that change, each with a checkbox, the number of paragraphs before and after, and a mark when it has audio.
- **Right:** the chosen Chapter as it would look, with every new break marked. A click on a mark takes that break out, and a second click puts it back. Text cannot be edited here.
- **Audio:** a new paragraph adds a pause, so the audio of a changed Chapter becomes Outdated. Chapters with audio start unticked, and a line says how many there are and why.
- **Bottom:** "Reflow 1,660 chapters", which asks for confirmation.
- Choices stay in this browser tab until the command runs. When the text of a Chapter changed meanwhile, its choices are dropped and the page says so.

### D. Applying and undo

- All ticked Chapters are changed or none.
- A Chapter keeps its Versions, and its text from before is kept as a Version.
- **Undo reflow** brings back the paragraphs as they were, for the whole command at once. It is offered until the next Reflow and survives a restart. A Chapter whose text or paragraphs changed since is left alone and counted, never overwritten.
- Undo makes audio that was valid before the Reflow valid again, unless the Chapter was narrated anew meanwhile.

## Server

- `POST /api/studio/books/{id}/reflow/preview` takes an optional list of Chapters and answers, for each Chapter that would change, its text version and the breaks as Sentence positions. It changes nothing.
- `POST /api/studio/books/{id}/reflow` takes Chapters with their text version and the chosen breaks. A changed text answers 409 and nothing is written. A break that is not between two Sentences of one text paragraph answers 400.
- `DELETE /api/studio/books/{id}/reflow` is Undo. It answers how many Chapters were restored and how many were left alone.
- The rules live in one pure function. The snapshot lives in the Book folder and is never published.

## Decisions made while building

**Rules**

- **No break after a line break.** Spec 023 lets no paragraph end with a line break, and formatting does not change, so a break is never proposed after a Sentence that ends with one, and Apply answers 400 for it. A long paragraph held together by line breaks can stay long.
- A tag (rule 3) is a Sentence of at most 100 characters that starts with neither a quotation mark nor a dash, right after a speech that ends with its closing mark, or after a line with a dash. The Sentence after the tag starts a new paragraph.
- A line with a dash has no closing mark, so its Sentence is the whole speech. A dash speech of several Sentences can be cut after its tag.
- Whether a straight quotation mark opens or closes is judged by its neighbours, not by counting. Curly and angle marks pair from the inside out.
- A straight mark that stands against a word, a dash, a bracket, another kind of mark or an ellipsis opens a speech, also at the start of a Sentence. One followed by punctuation and then a space (`".`, `",`) closes.
- Of several quotations in one Sentence, the last closing mark says whether the Sentence ends a speech. End punctuation is looked for past other closing marks, so a mark typed twice (`!""`) changes nothing.
- A speech whose opening mark finds its closing mark stays whole, however long it is. The 1,500 characters apply only to an opening mark without one. A second straight opening mark means that the first was never closed.
- A quotation that opens in the middle of a Sentence and closes in the same Sentence is a speech only when the end punctuation stands inside the closing mark (`."`, `!”`). With it outside (`".`) these are quoted words, and narration is cut by length.
- Measured on the 2,015-Chapter copy: 97,511 paragraphs, 99.66 % of them at most 600 characters (99.85 % when the limit also cut closed speeches). The longest is one Sentence of 7,702 characters; the longest of several Sentences grew from 1,792 to 2,747.
- An open speech (rule 2) wins over dialogue (rule 1) and length (rule 4). The Sentence in which it opens counts towards the 1,500 characters.
- The Introduction is never reflowed: it is written from the Book details.

**Command and undo**

- The snapshot is `reflow/` in the Book folder: the Chapter files as they were and a plan of what each became. It replaces the snapshot of the Reflow before, which is set aside as `reflow.previous/` until the new Reflow has succeeded: a Reflow that fails puts it back with its undo. A program that stops part way leaves a Book that can be undone or did not change, but the undo of the earlier Reflow can then be lost.
- "Narrated anew" means that the Chapter's narration record differs from the one at the time of the Reflow. Clearing audio does not hold Undo back.
- A Chapter that already has its old text counts as restored. Undo removes the snapshot even when Chapters were left alone. Versions are not rolled back.
- A Reflow changes texts, so "Undo split" of an earlier Bulk Split leaves those Chapters alone. Undo the Reflow first.
- The preview is answered while jobs run, and takes an empty body as "all Chapters". Apply and Undo are refused then, and hold off a new Narration Job or Publish until they are done.
- Whether a Publish runs comes from `GET /api/studio/books/{id}/publish/job`, which reads nothing from disk. The Publish panel reports a job it starts or sees at once.
- The confirmation says when the Reflow before this one can no longer be undone.
- A Chapter counts as having a long paragraph only when the rules would break it, so the command is off exactly when the preview would be empty.

**Page**

- The line at the top counts all Chapters listed, ticked or not; the button counts what will run.
- The commands open the preview even from the Chapter menu; nothing changes without its button. Undo is also in the Book menu ("Undo reflow…"), for when no paragraph is long any more.

## Known limits

- A speech closed with a wrong mark, such as an apostrophe, counts as not closed.
- The rules do not understand the text. A change of scene without a mark, or thoughts without quotation marks, are not recognised.
- Paragraphs that were cut in the middle of a Sentence, as in some PDF files, are not joined.
- Text without Sentence ends cannot be broken.
- A speech interrupted by who speaks, with the end punctuation outside the last mark (`"Đi", Lan nói, "đi ngay".`), counts as narration.
- A closing straight mark typed after a space and directly before a dash, bracket or ellipsis counts as an opening one.

## Out of scope

AI, joining paragraphs, correcting punctuation, settings for the lengths, a Reflow during import.

## Acceptance

- Property test over random texts: the Sentences and their formatting before and after are identical and in the same order, every old break is still there, and the breaks follow the rules.
- Tests for each rule in Vietnamese and English, with straight and curly quotation marks, dashes, a missing closing mark, a speech of several Sentences, and a speech inside a Sentence.
- Undo gives byte-identical Chapter files when nothing changed since.
- On a copy of the 2,010-Chapter Book: preview and apply finish in under 5 seconds each, the page stays usable, and 99 % of the new paragraphs have at most 600 characters.
- A Chapter without audio that is reflowed and then narrated has a pause at every new break.
- Keyboard use of the whole page, English and Vietnamese strings with none missing.

# Spec 025: Introduction, Credits for Listeners and front pages

Spec 033 replaces "Exclude": a contents list or information page is proposed for Leave out, and a page with real text for Text only, unticked. Both use the chapters endpoint with `choice` and `openingPages: true`.

Studio and Hosting. Built after spec 024, whose review page it extends. The published manifest gains two optional fields.

## Why

Many ebooks open with a page that is not part of the story: a list of all Chapters, who made the file, links and advertising. It is useless as narration, and the list is already the Chapter list. What is worth keeping, the author and the translator, belongs in the Book's details. The metadata inside such files is often wrong, for example a title that ends in "Created with GetTextFromHtml", or the file maker as the author.

- A Listener hears Chapter 1 with no word about what the Book is or who wrote and translated it.
- Contributors and Credits are only used by Export. A Listener on the phone never sees them.
- The author has to copy names from the front page by hand, and cannot delete a page that is only noise.

## Behaviour

### A. Introduction

- The **Introduction** is a short Chapter at the start of a Book, written by Studio from the Book details and narrated with the Narrator Voice. It is narrated, previewed and published like any Chapter, so Hosting needs nothing new to play it.
- The text has one paragraph per line, and a line without a value is left out:

  | | Vietnamese Book | English Book |
  | :-- | :-- | :-- |
  | Chapter title | Giới thiệu | Introduction |
  | 1 | {Title}. | {Title}. |
  | 2 | Tác giả: {Author}. | Written by {Author}. |
  | 3 | Người dịch: {Translators}. | Translated by {Translators}. |
  | 4 | Biên tập: {Editors}. | Edited by {Editors}. |
  | 5 | Giọng đọc: {Voice}. | Narrated by {Voice}. |

- {Voice} is the display name of the Narrator Voice ("Tiểu Áo"), or the name of a built-in voice. A voice that has only a technical id is left out. The name is saved with the voice, so the text does not depend on the TTS service being reachable.
- Compilers, publishers, other contributors and Credits are never spoken: they often hold links, phone numbers and advertising.
- When the Book details change, the text follows and its audio becomes Outdated, as with any edited text.
- The author can edit the text. From then on it no longer follows the details, and the page says so with a "Use Book details" button that goes back.
- A new import gets an Introduction. A Book imported earlier does not change by itself: its ⋯ menu has "Add Introduction". The author can exclude or delete it.
- There is at most one, it is always first, and it shows as "Introduction" in the list. Split and Merge are not offered on it, and "Merge with next" of no other Chapter can reach it. It has no Chapter number and is not part of the Chapter Check.
- Export leaves it out, because the exported file has its own Credits page.
- A Listener who already started the Book keeps their Progress. Only "Start listening" begins with the Introduction.

### B. Credits on Hosting

- The Book page on the phone gets an "About this Book" section below the Start button: author, each Contributor with their role, and the Credits text. It is closed by default and missing when there is nothing to show beyond the author.
- Credits are plain text with their line breaks. A link in them is not clickable, because the text can come from an unknown file.
- It works offline for a downloaded Book. A Book published earlier shows nothing until it is published again.
- Changing Contributors or Credits marks the Book as changed since the last Publish, like the title does today. Publishing it again sends no audio.

### C. Front pages at import

The review of spec 024 gets a second section, "Front pages". It covers the text before the first numbered Chapter, at most the first 5 Chapters. The notice counts it: "Front page found. Review".

- **Exclude is proposed** for a page that is a contents list (10 or more lines or matches that name Chapters) or an information page (at least two labels as below). It is ticked unless the page also holds more than 300 characters of other text: a foreword or a prologue that carries a label or two is listed, not ticked. A page without a list or labels is not proposed.
- **Details found.** Labels, each with its colon, are read into proposals: author (Tác giả, Author), translator (Dịch giả, Người dịch, Dịch, Translator), editor (Biên tập, Editor), title (Truyện, Tên truyện, Title), and source (Nguồn, Source) into Credits. Each shows the present value next to the found one. The importer joins lines, so one paragraph may hold several labels: a label counts at the start of the paragraph, after a break or a separator, or after another label's value, and its value ends at the next label or separator (`|`, `•`, `·`, `;`, or a dash between spaces). A title that holds such a separator is therefore cut there; the author corrects it in the Book details.
- A proposal is ticked only when the present value is empty. A present title that ends in a known converter mark ("Created with …") is proposed without it, unticked.
- A value with a web address, a phone number or an offer to sell is shown but never ticked. So is a value that still holds another label. Nothing changes before the author presses Apply.

### D. Delete a Chapter

- The Chapter's ⋯ menu gets "Delete Chapter", last and separated. The confirmation names the Chapter, says that its text and audio are removed and this cannot be undone, and offers Exclude instead.
- It is disabled with a reason while a Narration Job runs for the Book and when no Chapter other than the Introduction would remain. The Introduction itself can be deleted.
- What is published stays until the next Publish. Undo of a Bulk Split that involved the Chapter skips it, as today.

## Server

- `POST /api/studio/books/{id}/introduction` adds the Introduction, or makes it follow the Book details again.
- `DELETE /api/studio/books/{id}/chapters/{cid}` deletes a Chapter.
- The scan of spec 024 also answers the front pages and the details found. Applying them uses the existing endpoints for Book details and Exclude.
- The published manifest gets optional `contributors` and `credits`, with the limits Studio already has; Hosting checks them again.
- **Hosting is updated before Studio.** The present Hosting refuses a manifest with unknown fields, so a newer Studio cannot publish a Book with Contributors to it. When that happens, Studio says that Hosting needs an update.

## Decisions taken while building

- **Exclude of a front page** is the existing Exclude endpoint with `openingPages: true`, so Chapters later split out of such a page are included.
- **Front pages apply in this order:** Book details first, then Exclude. When the details are refused, no page is excluded.
- **A page with more than 3,000 characters of other text** is not proposed, so a story that happens to hold two labels is left alone. From 301 to 3,000 characters the page is listed but not ticked. Only the first 5 Chapters before the first numbered Chapter are read, and a Book's only Chapter is never proposed.
- **The review has one scroll area.** The front pages take the height they need and the headings below keep theirs. The "Front pages" heading folds the section, which happens by itself after Apply; a folded section applies nothing.
- **A page holding ticked headings** is left to the split; only the lines before its first ticked heading are read.
- **A title or an author** ticks one proposal at a time. A converter mark is removed only in a proposal, never on import.
- **Source** is added to Credits as "Nguồn: …" (Vietnamese) or "Source: …".
- **Advertising lines** are shown as plain text with nothing to tick.
- **Editing** means a changed title or paragraph, or a deleted paragraph. Saving unchanged text does not stop the Introduction following the details.
- **Delete Chapter is also refused while a Publish of the Book runs**, which reads its files.
- **The Introduction alone is not published.** With every Chapter of the text excluded, Publish says that no Chapter is included, as before the Introduction existed.
- **A saved place in a deleted Chapter** shows "This chapter is not in the book." with a link to the Chapter list.
- **The older Hosting** is recognised by its answer to the commit (`400 invalid JSON body`) when the manifest holds Contributors or Credits. The files are uploaded before that answer; a later publish reuses them.
- **A Book that already has Contributors or Credits** shows as changed since its last Publish after the Studio update.

## Out of scope

Music or a second voice in the Introduction; a closing announcement; speaking Credits; reading details from the web or with AI; deleting many Chapters at once; undo for Delete Chapter.

## Acceptance

- A new Vietnamese Book with an author and a translator gets an Introduction that names both. Changing the translator makes it Outdated; after an edit by hand it no longer changes.
- A front page with a contents list and "Tác giả: …" is proposed for Exclude, and the author's name is offered. A Zalo or Facebook line is never ticked. A foreword is not proposed.
- On the phone, a Book with a translator and Credits shows both, also offline. HTML and links in Credits appear as plain text.
- A Listener in the middle of a Book continues at the same Sentence after the Book is published again with an Introduction.
- A Book published before this slice still opens and plays.
- Export of a Book with an Introduction contains the same Chapters as before.
- Deleting a Chapter removes its text, audio, timings and cache, and leaves every other Chapter unchanged.

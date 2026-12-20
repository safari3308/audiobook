# Spec 008: PDF Import (Studio)

- **Issue:** #8
- **Roadmap slice:** 7
- **Builds on:** [002 import and chapters](../002-import-and-chapters/spec.md)

## Goal

The author uploads a PDF that has a text layer and gets a **Book** like any other import: title, author, language, **Chapters** and paragraphs, ready to be reviewed and fixed in the chapter editor. Scanned PDFs (images only) are refused with a clear message; text recognition is out of scope.

## User Scenarios

1. Upload a novel exported from a word processor. Chapters appear at its chapter headings, page numbers and the running title are gone, and paragraphs that run across a page break are whole.
2. Upload a PDF with bookmarks (an outline). The top-level bookmarks name the chapters.
3. Upload a PDF whose chapter titles are not larger than the text but start with "Chapter 3" or "Chương 4". Chapters start at those lines.
4. Upload a scan. The error says the file has no text layer.
5. Upload a password-protected or broken PDF. The error says so and nothing is created.
6. Something is still wrong after import (a stray heading, a column mix-up). Fix it in the chapter editor as for any other format.

## Functional Requirements

- **FR-1:** `.pdf` is accepted by `POST /api/studio/books`; `sourceFormat` is `pdf`. The upload limit and cleaning rules of spec 002 apply. A PDF over 3000 pages, a password-protected or unsupported-encryption PDF, a PDF that cannot be parsed, or one without any text is rejected with `400`. The parser never takes the process down: a panic on one page skips that page (the import fails only if every page fails), a panic elsewhere becomes `400`. Decoded page content is capped at 4 MB per page and 48 MB per file, text at 400,000 lines, and an import is abandoned after 90 seconds, each with `400`.
- **FR-2 Lines:** pieces of text on a page are grouped into lines by baseline (within 0.4 of the font size) and ordered top to bottom, left to right. A space is inserted where the gap between pieces exceeds 0.15 of the font size.
- **FR-3 Running text:** page numbers ("12", "- 12 -", "Page 12", "Trang 12", Roman numerals, "3 / 40") among the first or last two lines of a page and within 12% of its top or bottom edge are dropped (Roman numerals must be well formed). So is any text there (digits ignored) that repeats on at least a third of the pages, with a minimum of three pages. Text set larger than the body is never treated as running text, so chapter headings that repeat their shape ("Chapter 3") survive.
- **FR-4 Footnotes:** lines in a font smaller than 85% of the body font in the lower 30% of a page (using the inherited MediaBox) are dropped; rotated pages are exempt. The body font is the most common size, weighted by characters.
- **FR-5 Paragraphs:** a new paragraph starts at a gap larger than 1.5 line pitches (the pitch is the 30th percentile of line distances; text edges are measured per page, so facing pages with mirrored margins work), or at a sentence end followed by an indented line or by a short line (under 75% of the text width). A page break ends a paragraph only when the page's last line ends a sentence (`. ! ? … : ;`, closing quotes allowed); otherwise the paragraph continues on the next page. A hyphen at a line end followed by a lowercase letter, or a soft hyphen, is removed and the halves joined. Ligature characters (ﬁ ﬂ ﬀ ﬃ ﬄ) become plain letters.
- **FR-6 Headings and chapters** (first rule that gives at least two chapters wins):
  1. Top-level bookmarks. A line that equals the next bookmark's title (letters and digits only, case ignored) is a heading and starts that **Chapter**, which takes the bookmark's title. Bookmarks are matched in reading order and one with no matching line (a cover) is skipped; if fewer than two match, bookmarks are ignored. A line's size is that of the font with most of its characters, so a drop cap does not make a heading.
  2. Chapter lines: headings of at most 80 characters that match "Chapter/Part/Chương/Phần/Hồi/Quyển" plus a number (same rule as TXT).
  3. Any heading: a line of at most 80 characters set at least 1.2 times larger than the body.
  Consecutive heading lines on one page (for example "Chapter 1" above its title) become one title. Without chapters the **Book** has one **Chapter** named after the file. Text before the first chapter is kept as its own **Chapter** unless it has fewer than 40 characters (a title page).
- **FR-7 Metadata:** the Info dictionary's Title and Author, falling back to the file name. Language is detected as for other formats. A cover is not extracted.

## Known limits

Two-column pages are read across both columns. Tables are read row by row. Right-to-left and vertical scripts are not handled. Hidden text, such as invisible OCR layers, is imported as is. Page-based headings in a font the same size as the body, and without bookmarks or a "Chapter N" pattern, are not detected; split chapters in the editor.

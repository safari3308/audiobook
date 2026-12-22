# Spec 002: Import and Chapter Editing (Studio)

- **Issue:** #3
- **Roadmap slice:** 2
- **ADR:** [0002 folder Book package](../../docs/adr/0002-filesystem-book-package.md)

## Goal

In **Studio**, the author uploads an EPUB, TXT or Markdown file and gets a **Book**: metadata, cover, and an ordered list of **Chapters** made of paragraphs and **Sentences**. The author fixes the structure (rename, exclude, merge, split, remove or correct paragraphs) before narration (slice 3).

## User Scenarios

1. Upload `dế-mèn.epub`. A **Book** appears with its title, author, cover, detected language (`vi`) and one **Chapter** per section, named from the table of contents.
2. The EPUB has "Copyright", "Acknowledgements" and a blank page. Exclude them so they are never narrated.
3. A chapter is really two chapters because the EPUB used one file. Split it at the paragraph where the second starts.
4. Two tiny chapters should be one. Merge a chapter with the next one.
5. A page header ("Trang 12") is stuck inside a paragraph list. Delete that paragraph. A typo is fixed by editing a paragraph.
6. Upload a plain `.txt` with "Chương 1 ...", "Chương 2 ..." lines. Chapters are created at those lines.
7. Upload a `.md` with `#` headings. Each heading starts a **Chapter**.
8. Upload an unsupported file, a corrupted EPUB, or a non-UTF-8 text file. The error says what is wrong and nothing is created.

## Functional Requirements

### Formats and parsing
- **FR-1:** Supported uploads: `.epub`, `.txt`, `.md`/`.markdown`. Others are rejected with `400`. Upload limit 100 MB.
- **FR-2 EPUB:** read `META-INF/container.xml`, the OPF package (title, creator, language, manifest, spine, cover), and the table of contents (EPUB 3 nav, else EPUB 2 NCX). One **Chapter** per spine document that has a table-of-contents entry; spine documents without an entry are appended to the previous **Chapter**; documents with fewer than 40 characters of text and no previous **Chapter** are dropped. Title: table of contents entry, else the first heading, else "Chapter N". Fragment-level entries (several chapters inside one file) are not split automatically; use the split action.
- **FR-3 Safety:** a zip with more than 10,000 entries, an entry above 50 MB uncompressed, or a total above 500 MB uncompressed is rejected. Internal links are resolved inside the archive and may not escape it.
- **FR-4 TXT:** must be valid UTF-8 (a UTF-8 BOM is stripped). A **Chapter** starts at a short line (80 characters or fewer) that starts with "Chương", "Chapter", "Phần", "Part", "Hồi" or "Quyển" followed by a number or numeral and sits after a blank line. No such line means one **Chapter** named after the file. Paragraphs are separated by blank lines; a file without blank lines uses one paragraph per line.
- **FR-5 Markdown:** a **Chapter** starts at each level-1 heading (or level-2 when the file has no level-1). Syntax is stripped to plain text (emphasis, links, images, code fences, list markers).
- **FR-6 HTML to text (EPUB):** block elements become paragraphs; headings become paragraphs of kind `heading`; `<sup>` and footnote reference links are dropped; scripts and styles are ignored.

### Text cleaning and structure
- **FR-7 Cleaning:** Unicode NFC normalization (important for Vietnamese), non-breaking and zero-width spaces and soft hyphens handled, whitespace collapsed, bracketed footnote markers like `[12]` removed, empty paragraphs dropped.
- **FR-8 Sentences:** each paragraph is split into **Sentences** at `.`, `!`, `?` and `…` followed by a space and a capital letter, digit or opening quote, ignoring decimals and a list of common abbreviations (Mr., Mrs., Dr., Prof., St., vs., TS., PGS., GS., ThS., TP.). Closing quotes and brackets stay with their sentence.
- **FR-9 Sentence ids:** `<first 8 hex of sha256 of the normalized sentence text>-<index of the sentence in the chapter>`. Stable across republishing for unchanged text.
- **FR-10 Language:** `vi` when at least 8% of the letters in the first 20,000 characters are Vietnamese-specific (đ, ă, â, ê, ô, ơ, ư and tone-marked vowels), else `en`. The author can change it.

### Book package (ADR-0002)
- **FR-11:** Stored under `<data-dir>/books/<book-id>/`: `book.json` (manifest), `chapters/<chapter-id>.json`, `cover.<ext>` when present. `book-id` and `chapter-id` are random 12-hex ids. Writes go through a temporary file and rename so a crash never leaves a half-written file.
- **FR-12 Manifest:** `{id, title, author, language, sourceFormat, sourceFileName, createdAt, updatedAt, cover, chapters: [{id, title, excluded}]}`. Chapter files hold `{id, paragraphs: [{kind, sentences: [{id, text}]}]}`.

### Studio API (registered in Studio mode only)
- `POST /api/studio/books` multipart field `file` returns the new **Book** (`201`).
- `GET /api/studio/books` lists books (newest first). `GET /api/studio/books/{id}` returns the manifest with per-chapter paragraph and character counts.
- `PUT /api/studio/books/{id}` updates title, author, language (`vi` or `en`; title required).
- `DELETE /api/studio/books/{id}` removes the **Book** folder. It never touches Hosting.
- `GET /api/studio/books/{id}/cover` returns the cover image.
- `GET /api/studio/books/{id}/chapters/{cid}` returns paragraphs and sentences.
- `PATCH /api/studio/books/{id}/chapters/{cid}` updates `title` and/or `excluded`.
- `POST .../chapters/{cid}/merge-next` merges the next **Chapter** into this one (keeps this title and the exclusion flag of this one).
- `POST .../chapters/{cid}/split` with `{ "paragraph": n, "title": "..." }` starts a new **Chapter** at paragraph `n` (1 <= n < paragraph count). Title optional. No text is lost. Without a title, a heading or a paragraph of at most 80 characters becomes the opening heading of the new **Chapter** and its title; a longer paragraph stays complete in the text and its shortened text is the title. Splitting at several paragraphs or **Chapters** at once follows the same rule. Amended 2026-12-22.
- `PUT .../chapters/{cid}/paragraphs/{n}` with `{ "text": "..." }` replaces a paragraph (re-split into sentences, sentence ids recomputed for the chapter). `DELETE .../paragraphs/{n}` removes it.
- Errors are JSON `{ "error": "..." }` with `400`, `404` or `413`. Ids are validated as 12 lowercase hex characters, so paths cannot escape the data directory.

### Studio UI
- **FR-13:** Books page: list with cover, title, author, language, chapter count; an import button and drag-and-drop area; delete with confirmation.
- **FR-14:** Book page: metadata form, chapter list with title, size, an exclude toggle and open link.
- **FR-15:** Chapter page: paragraph list with edit, delete, and "start a new chapter here"; rename; exclude; merge with next.
- All strings use Lingui (`en` and `vi`).

## Out of Scope

PDF (slice 7, see spec 008), narration and TTS normalization of numbers (slice 3), publishing (slice 4), reordering chapters, images inside the reader, automatic fragment-level EPUB splitting.

## Success Criteria

- Importing an EPUB, a TXT and a Markdown fixture yields the expected chapters, titles, language and sentence counts.
- Corrupt, oversized and malicious archives are rejected without creating a **Book**.
- Go packages and new web code reach at least 80% coverage; all gates pass.

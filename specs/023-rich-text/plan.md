# Plan 023

1. **Model (Go, tests first).** `marks` on `Sentence`, kinds `quote` and `break`, normal form and checks. One function cleans text and moves its marks along: `text.Clean` changes lengths (NFC, spaces, footnote marks), so positions from before cleaning are not valid afterwards. A second one splits a paragraph with marks into Sentences.
2. **Text operations.** `SaveText`, `matchParagraphs`, Split, Merge, Bulk Split, Undo, Versions and the version of a Chapter include the formatting; `TextHash` skips `break`. Go through every use of `buildParagraph`, `KindText`, `KindHeading` and `Paragraph.Text`.
3. **Import.** `htmltext.go` keeps a stack of formats while it walks; `markdown.go` stops deleting the marks; `txt.go` finds scene breaks.
4. **Export.** Write the elements from the marks, with every text part escaped.
5. **Editor (web).** Tiptap's bold, italic, blockquote, horizontal rule and hard break, all MIT. `editorText.ts` converts between the document and the stored form in both directions. Paste goes through the same schema.
6. **Reader (web).** One small component draws a Sentence with its marks for Hosting and Preview; the word lookup works on the pieces.
7. **Hosting.** Confirm that Chapter files are stored and served unchanged, and test with the last released version.
8. i18n and vi strings, ADR-0009, glossary, roadmap, checks in Studio, on Hosting and with an exported EPUB.

Each of steps 1 to 4 can be merged on its own if the slice gets too large: until step 5 nothing in the interface changes, but then the editor must refuse to save a Chapter with formatting, or it would drop it.

## Decisions

- **Marks beside the text, not HTML or Tiptap JSON in the file.** The plain text stays what is narrated, searched and hashed, older readers keep working, and no markup from a file can reach the page. See ADR-0009.
- **Marks per Sentence, not per paragraph.** The reader draws Sentences, and Split, Merge and Reflow (spec 021) move whole Sentences. Formatting across several Sentences is stored on each.
- **Code points, not bytes or UTF-16.** Go and the browser count differently; code points mean the same in both. The web code converts in one place.
- **A scene break is a paragraph without Sentences.** It takes no Sentence position, so ids and Progress stay.
- **No pause at a scene break.** It would make formatting change the audio, against the author's decision. It can be added later as its own setting.
- **Built before Reflow and the Console.** It touches the most parts, and Reflow then carries formatting without extra work.

## Risks

- **Wrong positions after cleaning** put the format on the wrong letters. This is the main source of errors: property tests with NFD text, footnote marks and emoji come first.
- **A code path that rebuilds Sentences from text** silently drops formatting. The search in step 2 and the Split and Merge tests guard against it.
- **An older Studio** opening the Book drops formatting on save. Studio is one program for one author, so this is documented, not blocked.

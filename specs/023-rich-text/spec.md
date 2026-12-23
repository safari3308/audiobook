# Spec 023: Rich text

Studio, Hosting and Export. Built right after spec 020. It extends the Book package in a compatible way (ADR-0009).

## Why

An import keeps only headings and plain paragraphs. Emphasis, quoted letters, poems and scene breaks are lost, so the text on the phone and in an exported EPUB is poorer than the source.

## Behaviour

### A. What is supported

| Format | EPUB and HTML | Markdown | TXT |
| :-- | :-- | :-- | :-- |
| **Bold** | `b`, `strong` | `**x**`, `__x__` | - |
| *Italic* | `i`, `em`, `cite`, `dfn`, `var` | `*x*`, `_x_` | - |
| Quote (a paragraph) | `blockquote` | `>` | - |
| Scene break | `hr`, or a paragraph of marks only | `***`, `---`, `___` | a line of marks only |
| Line break in a paragraph | `br` | two spaces or `\` at the line end | - |

- "Marks only" means at least three of `* ~ - – — • # _ =`, with or without spaces, or a single `*` or `⁂`. A paragraph of dots stays text: in novels it is a silence.
- PDF has no formatting except headings, as today.
- Nothing else is supported: no underline, colour, alignment, font, size, link, list, table, picture, mathematics, CSS or video. Their text is kept as today, and footnotes stay removed.
- A quote paragraph, and a paragraph only partly bold or italic, does not become a heading when a Split puts it first; a line wholly bold or italic may.
- A heading and a Chapter title hold plain text. Formatting inside them is dropped, and a line break becomes a space.
- Nested quotes become one level. A heading inside a quote stays a heading.

### B. The editor

- Select text and press Cmd/Ctrl+B or Cmd/Ctrl+I, or use the small bar that shows above a selection with Bold, Italic and Quote. The bar can be reached and used by keyboard and does not cover the selected line.
- The "/" menu and the paragraph handle offer Quote and Scene break next to Heading and Text.
- Shift+Enter makes a line break. Enter at the end of a quote continues it; Enter in an empty quote line leaves it.
- Typing `**bold**`, `*italic*`, `> ` at the start of a paragraph or `---` alone in one formats at once. One Undo gives the typed characters back.
- Pasting keeps the supported formatting and drops the rest. Cmd/Ctrl+Shift+V pastes plain text.
- Two or more line breaks in a row, and a blank line in preformatted text, end a paragraph; a single line end in preformatted text is a space. A paragraph never holds a blank line.
- Formatting is saved, kept in Versions and compared in a conflict like text. Restore brings it back. The comparison of Versions marks a paragraph whose formatting changed.
- Split, Merge, Bulk Split, Undo and Find keep the formatting. A cut inside bold text leaves both sides bold. A line break exactly at the cut becomes the paragraph break, and only Undo brings it back. A Split never makes a Chapter of scene breaks only.
- A scene break is never "the first paragraph": the heading behind it opens its Chapter, for the Chapter Check, titles, splits and export. An import drops scene breaks before the first words of a Chapter. A break the author types above a heading keeps that heading from being read as the title line.
- A Bulk Split leaves out a cut with only scene breaks before it, splits the others, and says how many headings were not split. The change to the first Chapter (title, Exclude) is made only with its first cut.
- A page opened before this change cannot save over a formatted Chapter: the save is refused and asks to reload.

### C. Narration

- The TTS service gets exactly the same text as without formatting.
- **Adding, changing or removing formatting never makes audio Outdated.** A scene break and a quote have no pause of their own.
- A line break counts as a space, for the voice and for the Sentences.
- An imported scene break is no text, so marks such as "* * *" are not sent to the TTS service any more.
- Turning a paragraph "* * *" of an existing Book into a scene break removes text and does make its audio Outdated.

### D. Hosting and Preview

- The reader shows bold, italic, quotes with a line at the side, a centred "⁂" for a scene break, and line breaks.
- The highlight of the current Sentence, a tap on a Sentence, the word lookup and Progress work as before, also when the formatting starts inside a word.
- A screen reader hears a scene break as a separator, and quotes as quotes.
- It works offline, like the rest of the Chapter.

### E. Export

The EPUB has `strong`, `em`, `blockquote`, `br` and `hr`. Importing the exported file gives the same paragraphs and formatting.

### F. Older Books and versions

- A Book without formatting reads and looks as today, and opening or saving it adds nothing to its files.
- Books imported earlier do not get their formatting back, because Studio does not keep the source file. The author can import the file again as a new Book or format by hand.
- An older Hosting shows the new text without formatting and loses no word; a quote is an ordinary paragraph and a scene break an empty one. Update Hosting first to see the formatting.
- An older Studio must not save a Book with formatting: it would drop it.

## The Book package

- A Sentence may have `marks`, a list of `{t, s, e}`: type `b`, `i` or `br`, start and end counted in Unicode code points of the Sentence's text. `br` has only `s`: the space at this place, or the one after the Sentence when `s` is its length, shows as a line break.
- A paragraph kind may be `quote`, or `break` for a scene break, which has no Sentences.
- `text` stays the full plain text. A reader that ignores `marks` is correct.
- Marks are in one normal form: sorted, not overlapping within a type, not empty, joined when they touch. Bold and italic never start or end on a space, and two runs with only spaces between them are one. A line break stands only on a space, or after a Sentence. The same formatting therefore always gives the same file.
- Sentence ids come from the text and its position only, so formatting does not change them. The text hash of the narration record skips scene breaks.
- Marks outside the text or of an unknown type are ignored when reading. The Studio API refuses them. No format is ever stored or sent as HTML.

## Known limits

- EPUB files that make italics with CSS classes only (`<span class="italic">`) lose them.
- Markdown marks inside words, such as `snake_case`, stay as typed.

## Out of scope

All formats named in A as not supported, a different voice for quotes or emphasis, pauses at scene breaks, formatting in the Introduction's generated text, keeping the source file.

## Acceptance

- **Same words:** property test over random documents: the plain text, Sentences and ids of an import with formatting equal those of the same file without it, except for scene breaks made of marks.
- **Round trip:** import, edit, save, open, export and import again keeps every format and every word. Random edits in the editor give the same marks after saving and opening.
- Every combination of adding and removing formats on a narrated Chapter leaves its audio valid, and the TTS service gets no request.
- Split at every position of a formatted paragraph and Merge again gives the paragraph from before.
- An older released Hosting accepts the published Book and shows all its text. Test it with the last release, not with a copy of its code.
- Text with `<script>`, `&` and quotation marks inside formatted parts is shown as text in the reader and escaped in the EPUB. The EPUB passes the checks the repository already uses.
- Vietnamese text in decomposed Unicode, emoji and text with removed footnote marks keep their formatting at the right letters.
- Typing in the largest Chapter keeps the goal of spec 020 (50 ms).
- The Hosting bundle does not load the editor. English and Vietnamese strings with none missing. Checked in a browser on Hosting at phone width.

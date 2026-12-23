# Plan 020

1. **Saving a whole text (Go, tests first).** `Store.SaveText` compares the base version, matches unchanged paragraphs by kind and text so that they keep their Sentences, builds the others with `buildParagraph`, and writes nothing when the result is the same. Title and opening heading are written together: Chapter file first, then the manifest, and a crash between them is repaired by the next save.
2. **Versions (Go).** Files in `history/<chapter-id>/` in the Book folder. `removeChapterFiles` removes them; Publish and Export never read that folder.
3. **Split at the cursor (Go).** `planSplit` of spec 024, with its own undo snapshot that also holds the Versions.
4. **Editor (web).** Tiptap with a document, paragraph, heading, text and undo only. Conversion between the API's paragraphs and the editor is a pure function with a round-trip property test.
5. **Autosave (web).** A hook with one save at a time: a change during a save starts the next one afterwards. It pauses while an input method is composing, and offers `flush()` to everything that needs the saved text.
6. **Title line, Read title aloud, conflict and Versions page.**
7. **Commands and the paragraph handle.** The Suggestion utility of Tiptap for "/", our own `Menu` for the handle.
8. **Remove** `ParagraphList`, its editing state and the endpoints that nothing uses.
9. i18n and vi strings, glossary, ADR-0002, roadmap, real-browser check.

## Decisions

- **Tiptap, only its MIT packages.** `@tiptap/core`, `pm`, `extensions`, `suggestion` and the four node packages were MIT at version 3.35.3 on 2026-12-22; check `@tiptap/react` when adding it. No paid extension, no Tiptap account, nothing is sent to Tiptap. Versions are pinned to one release. Rejected: a plain textarea for the whole Chapter (no headings, no marks for find) and `contenteditable` by hand (input methods and undo are hard to get right).
- **The stored format does not change.** The server still decides where Sentences end. The editor knows only paragraphs and their kind, so it can be replaced later.
- **The whole Chapter is sent, not single edits.** Chapters are small (25 KB typical, 230 KB at most in the test Book) and one request cannot leave half an edit behind.
- **Title and heading stay two values in the files.** Merging them would change narration of every existing Chapter whose title is not in its text.
- **A Version is kept before a session, not on a timer.** Ten Versions then reach back over ten sittings instead of ten minutes.
- **No copy of unsaved text in the browser.** Studio runs on the same computer; a copy that comes back later could overwrite newer text.

## Risks

- **Vietnamese input.** Input methods rewrite the letters before the cursor. Saving must never replace the page's content while composing, and the answer to a save must not move the cursor. Test with real macOS Telex, not only with simulated events.
- **Sentences that `buildParagraph` would cut differently.** A Split inside a paragraph can leave such ones; that is why unchanged paragraphs keep theirs.
- **Bundle size.** The editor is loaded only on the Chapter page of Studio. Hosting must not load it.
- **jsdom has no layout.** Commands and saving are tested on the editor's state; the menu position and the cursor in a real browser.

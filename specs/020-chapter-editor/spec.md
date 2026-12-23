# Spec 020: Chapter editor

Studio only. The package that is published does not change, and neither does Hosting.

## Why

- Editing works one paragraph at a time: hover, press the pencil, edit in a small box, press Save. Joining two paragraphs or starting a new one is not possible.
- Typed text is lost without a question when the author opens another Chapter, presses the browser's Back or uses a tab shortcut.
- A wrong edit cannot be taken back. The old text is gone.
- The title shows twice: in the title field, and as the first heading of the text.

## Behaviour

### A. The page

- The Chapter is one page of text. Click anywhere and type. Enter starts a paragraph, Backspace at its start joins it to the one before, and undo and redo work across the whole Chapter.
- There are two kinds of block, as today: paragraph and heading. Bold, italics, quotes and line breaks come with spec 023; until then Shift+Enter does the same as Enter.
- Pasted text is plain text. Blank lines separate paragraphs; without blank lines, every line is a paragraph. Pictures, tables and links leave only their text.
- Find, "Split at all matches", the player, keeping the place after a change, and the note on the Introduction work as before.
- Tab leaves the text, so the keyboard is never trapped. Alt+Up and Alt+Down do not change the Chapter while the cursor is in the text.

### B. The title is the first line

- The first line of the page is the Chapter title. The separate title field and its Rename button are gone.
- When the text starts with a heading that gives the title, the two are one line. Changing it changes both.
- Otherwise the line carries a switch, **Read aloud**, which is off: the title is only in the Chapter list, as today. Turning it on puts the title into the text as its opening heading. Turning it off takes that heading out of the text and keeps the title. _Renamed later:_ the switch says **Read title aloud**, because **Read aloud** read as "narrate this Chapter". A tooltip says that it is only about the title and that Exclude leaves a Chapter out of narration.
- Opening a Chapter never changes its text or title. An empty title is not saved; the old one comes back when the cursor leaves the line.

### C. Autosave

- Text is saved about 1 second after the last key, at the latest every 10 seconds while typing, and at once before anything that needs it: opening another Chapter, narrating, Preview, Split, Merge, the Chapter Check, Publish, Export.
- The toolbar says "Saving…", "Saved" or "Not saved. Trying again." There is no Save button.
- When saving fails, the text stays on the page and Studio tries again. Leaving the Chapter, reloading or closing the tab then asks first.
- **No false change.** Paragraphs that were not touched keep their Sentences exactly. Opening, clicking around, or typing something and taking it back leaves the audio valid. A real change makes it Outdated, and returning to the narrated text makes it valid again.
- **Two places at once.** A save names the text it was based on. If the Chapter was changed meanwhile, for example in a second tab, nothing is overwritten: the page offers "Use the other text" and "Keep mine", and the text that is not chosen becomes a version (D).
- A Chapter with no text is not saved. The page says so and offers Exclude and Delete.
- Editing while a Narration Job runs stays possible. A Chapter that is changed while it is narrated ends as Outdated.

### D. Versions

- The first change after 10 minutes without one keeps the text as it was before. So a **Version** is the text before one editing session, not after every key.
- The 10 newest per Chapter are kept, with title, text and time. They are in the Book's folder and are never published or exported.
- "Versions" in the Chapter's ⋯ menu opens a list. Choosing one shows its text with the changed paragraphs marked. "Restore" first keeps the present text as a Version, so a restore can be taken back.
- "Split at all matches", Split, Merge and the Chapter Check start the list of the Chapters involved anew, because an older text would then repeat or miss what moved. Undo of the split brings the list back. Delete Chapter removes it.

### E. Commands

"/" at the start of a paragraph or after a space opens a menu at the cursor. Typing filters it by English and Vietnamese names, the arrow keys and Enter choose, and Escape closes it and leaves the "/" as text. A "/" inside a word, as in "24/7", opens nothing.

| Command | What it does |
| :-- | :-- |
| `/split-chapter` | Starts a new Chapter at the cursor |
| `/merge-next` | Adds the next Chapter to the end of this one, after a confirmation |
| `/heading` | Makes this paragraph a heading |
| `/text` | Makes this heading a paragraph |

- **`/split-chapter`:** everything after the cursor moves to the new Chapter, and no text is lost. If the first moved paragraph has at most 80 characters, it becomes the opening heading and the title. A longer one stays text; the new Chapter gets its first words as the title, the cursor stands in the title line, and a title typed there is read aloud.
- Studio opens the new Chapter with "New chapter created. Undo". Undo puts the text back exactly, and is offered until the next change to either Chapter.
- At the very start or end of a Chapter the command is shown disabled with a reason. The Introduction has only `/text` and `/heading`.
- The same commands, and Delete, are in a menu on a handle at the left of the paragraph under the mouse or cursor. The handle does not drag. Its Split starts at that paragraph.

### F. What goes away

The pencil, scissors and bin at each paragraph, the paragraph box with Save and Cancel, the title field, and the rule that Split, Undo and the Chapter Check wait for an open paragraph editor: they save first instead.

## Server

- `PUT /api/studio/books/{id}/chapters/{cid}/text` takes the title, whether it is read aloud, the paragraphs (kind and text) and the version of the text they are based on. It answers the new version and Sentences, 409 with the present text when the base is old, and 400 for empty text.
- Loading a Chapter also answers its text version.
- `GET .../versions`, `GET .../versions/{n}`, `POST .../versions/{n}/restore`.
- Split takes a position inside a paragraph, using the cutting of spec 024, and has its own Undo. It does not replace the Undo of the latest Bulk Split.
- The endpoints for a single paragraph are removed when nothing uses them.

## Decisions made while building

- Changing only a paragraph's kind (heading or text) does not make audio Outdated when the paragraph is one Sentence: the text hash does not cover the kind, and covering it would make every narrated Chapter Outdated. Only the length of one pause differs. A heading is one Sentence, so changing the kind of a paragraph with several Sentences does make it Outdated. Turning Read title aloud on or off changes the Sentences, so it does.
- A save names a version with a title part and a text part. It is refused only when a part differs both from the text it was based on and from what is saved, so a repeated save after a lost answer is no conflict.
- "Keep mine" and "Use the other text" keep the other one as a Version (`POST .../versions` for the latter). "Use Book details" keeps the hand-written Introduction as a Version.
- The server still cleans saved text as the importer does (for example footnote marks such as "[12]" are removed). The page shows what was typed until it is loaded again.
- The cursor split is `POST .../split-at` with the paragraph, its text and the text before the cursor. Splitting is allowed while a Narration Job runs; its Undo is refused then. Only the latest split at the cursor can be undone.
- Text typed while another action rewrites the Chapter (merge, split, restore) is kept, and its save asks which text to keep.
- A saver that is on screen is never disposed. After a merge, restore or rewrite it stays until the new text is loaded; a failed load is shown with "Try again".
- A Chapter is read-only, for keys, the paragraph handle and commands alike, while it is being removed (merge with next, Delete, Undo of a split). Before a merge or an Undo its text is saved, and nothing is removed if that fails. Delete does not save first.
- "Saved" means the server has confirmed the text on the page. A save that was never answered keeps the text unsaved, also when the change was taken back. An answer to a load that is older than the last accepted save is dropped and the Chapter is loaded again.
- A reload that fails keeps what is on screen, says so, and is tried again; only a failed first load replaces the page. When the editor's code cannot be loaded, the page offers to reload.
- A split, merge or restore refused because the Chapter changed elsewhere loads the new text, so that it can be tried again.
- A split cuts nothing when the text changed while it was being saved.
- While something is marked by Find, paragraphs off the screen are not drawn, so that a broad search does not slow typing in a long Chapter.
- A Chapter that cannot be saved blocks only the actions that need its text. The message names it and offers to open it. An excluded empty Chapter blocks nothing.
- Publish and Export save at the click and stop, saying why, when saving fails.
- Closing tabs or leaving a Chapter asks only when text would be lost; text waiting to be saved is kept while the page is open.
- A read-aloud title is cleaned like the text before it is saved, so title and heading agree. Switching "Read title aloud" off and on again restores the full heading while the page stays open, not after a reload.
- The Introduction counts as edited only when its text differs from what the Book details give, after a save and after a restore.
- Restoring a Version never drops that Version to make room. Undo of a Bulk Split brings the Versions back as they were before it.
- The single split and paragraph endpoints are removed. `PATCH .../chapters/{cid}` stays.

## Out of scope

Formatting (023), Reflow (021), dragging paragraphs, reordering Chapters, several authors at once, comments, spell checking beyond the browser's own, AI features, Versions of the Book details.

## Acceptance

- Typing in a paragraph, waiting 2 seconds and reloading shows the new text. So does typing and at once opening another Chapter.
- Opening and leaving every Chapter of a narrated Book changes no file and makes no audio Outdated.
- Changing one word makes the Chapter Outdated; typing the old word back makes it valid. Narrating again after a small change makes only the changed passages anew.
- With Studio stopped, the page says "Not saved"; after a restart the text is saved without a further key.
- Two tabs with different edits of one Chapter: neither text is lost.
- After three editing sessions there are three Versions. Restoring the first and then the newest gives the present text back exactly.
- `/split-chapter` in the middle of a paragraph, then Undo, gives the Chapter back byte for byte. Without Undo, the text of the two Chapters together is the old text.
- Vietnamese typed with the macOS Telex and VNI input methods is saved correctly, and an autosave in the middle of a word does not disturb it.
- The largest Chapter of the test Book (230 KB of JSON) reacts to a key within 50 ms.
- A published package contains no Versions.
- Everything above works with the keyboard alone.

# Spec 035: Select Text for a Menu, and Bookmarks

**State:** the author decided the open questions on 2026-12-27. After the trial on phones, selecting text was chosen over the long press. The menu (PR 1) and Bookmarks (PR 2) are built; the acceptance list is still to be tried on real phones.

## Problem

- One tap on a Sentence moves the audio there. While scrolling or holding the phone this happens by accident, and the Listener loses the place.
- Looking up a word needs a separate mode ("Look up words") that has to be turned on above the text first.
- A Listener cannot mark a passage and come back to it, as other reading apps allow. Progress is one moving place, not a mark.

## Proposal

### Selecting text

1. **A tap on the text does nothing to the audio,** on Hosting and in Studio's Preview. This replaces the tap on a Sentence of specs 006 and 013 and the lookup mode of spec 009; the button "Look up words" goes away.
2. **Selecting text opens a small menu.** A long press selects the word, as phones do, and the handles make the selection longer; on a computer, select with the mouse or double-click a word.

   | Entry | What it does |
   | :-- | :-- |
   | Look up | opens the dictionary panel with the selected words. Shown only when the selection is short enough for the dictionary (spec 009, FR-2) |
   | Listen from here | plays from the start of the Sentence in which the selection begins |
   | Bookmark | keeps the selection, and says so; the entry becomes "Remove bookmark" when exactly this selection is a Bookmark |

   Studio's Preview has the same menu with "Listen from here" only. Without audio it has no menu.

3. **The menu stands at a fixed place at the bottom,** above the player bar (spec 032), not beside the selection. Phones show their own menu (Copy, Look Up, Translate) beside a selection, a web page cannot remove it reliably, and two menus on top of each other would be unusable.
4. **While text is selected the page stops following the audio.** When the selection is gone it follows again, but only if it did before. The audio does not stop.

### Bookmarks

5. **A Bookmark is a selection:** where it starts, the selected words, its Chapter and the time it was made. The same words at the same place are one Bookmark, also when two devices make it; the first time counts. Other words in the same Sentence are another Bookmark. It belongs to one Listener and is on all of their devices. It is not Progress: setting or opening one does not change what is offered as the saved place, until the Listener plays from it.
6. **A Sentence in which a Bookmark starts shows a small sign** in the text.
7. **The Book page and the listening page have "Bookmarks":** a list in the order of the Book with the Chapter, the selected words and the date. A tap opens the Chapter at that Sentence without playing; "Listen from here" is beside it. An entry can be removed, with Undo.

## Rules for the build

- **Storage:** a table in Hosting's `app.db`, one row per Listener and Bookmark, so `deploy/backup.sh` includes it. Routes are scoped to the signed-in Listener like Progress, with a small body limit, unknown fields refused and at most 500 Bookmarks per Book.
- **Anchor:** `chapterId`, `sentenceId`, `sentenceIndex` in the order of the text, and `start`, the position in the Sentence in code points (ADR-0009). After a republish a Bookmark opens at the Sentence with its id; otherwise at the nearest Sentence with the same words, because an id ends with the position and changes when text is added before it; otherwise at the Sentence at that position. It always shows its stored words. When the Chapter is gone, it stays in the list, marked as not found, and can be removed.
- **Words:** white space is made single and trimmed, and at most 200 code points are kept. Longer selections that start at the same place with the same 200 are the same Bookmark.
- **Several devices and offline:** Chapter, Sentence, start and words are the identity, so sending twice, or adding on two devices, makes one Bookmark. There is no id to make and no conflict question; the change that reaches Hosting last counts. Changes made offline are kept and sent later, and are cleared on sign-out like the queued Progress.
- **Privacy:** Bookmarks hold a few words of the Book and are readable only by their Listener. They are never logged.
- **Opening a Bookmark** in the Chapter that is being listened to only scrolls; the audio goes on. In another Chapter it does what a tap in the Chapter list does today: the running session ends with its place saved, and the Chapter opens silent. Nothing is saved as Progress there until the Listener plays.
- **Selecting must work on real phones first.** Sentences are buttons today (`role="button"`), which can keep a phone from selecting across them. A trial on an iPhone and an Android phone comes before the rest is built. If selecting is unreliable there, a long press on a Sentence opens the same menu for that Sentence.
- **Keyboard and screen readers** lose the tap on a Sentence as well. A focused Sentence opens the same menu with Enter, and all entries have names. A Chapter must not become thousands of stops for the Tab key; the arrow keys move between Sentences.
- Selecting must not redraw the whole Chapter, and new audio positions must not clear a selection.
- With spec 033, "Listen from here" is absent in a Chapter without audio; Look up and Bookmark stay.

## Decisions on the open questions

1. Selecting text opens the menu, not a long press of some seconds. A long press on a Sentence is only the fallback if the trial fails.
2. "Look up words" is removed.
3. Studio's Preview works the same way: select, then "Listen from here". One behaviour in both modes; the tap on a Sentence is gone everywhere.
4. A Bookmark has no note in this spec.
5. There is one list per Book, none for all Books.
6. The same words at the same place are kept once.

## Out of scope

Coloured highlights, notes, sharing or exporting Bookmarks, Bookmarks in Studio, saved words, offline dictionaries.

## Acceptance

- Scrolling and tapping anywhere in the text for a minute never moves the audio, on an iPhone and on an Android phone.
- A Listener selects a Vietnamese word of two syllables, looks it up, closes the panel, and the audio has gone on.
- "Listen from here" plays from the selected Sentence, on an iPhone with one tap, and Progress follows.
- In Studio's Preview a click on the text does nothing; selecting and "Listen from here" plays from that Sentence.
- The same selection bookmarked on two devices, one of them offline, is one entry in the list.
- A Bookmark made on the phone is on the computer after opening the Book there. One made offline arrives after the phone is online again, once.
- After the Book is published again with changed text, every Bookmark opens at the right or the nearest Sentence, or says that its Chapter is gone.
- One Listener can never read or remove a Bookmark of another.
- Everything works with a keyboard and has names for a screen reader, in English and Vietnamese.

# 013 — Studio Preview

The author edits and narrates a Book in Studio but only sees how a Listener will meet it after Publish. This slice adds a read-only **Preview** (GLOSSARY): a Chapter shown the way the Listener reader shows it, with its narrated audio and the current Sentence highlighted. It reuses the reader components and writes no **Progress**.

## Behaviour

- **Route:** `/books/:id/preview/:cid`, nested in the Book workspace like the Chapter editor (the rail and inspector stay). The Chapter editor header has a **Preview** link; the Preview header has **Edit**. The workspace header has a **Preview** button that opens the first included Chapter.
- **Backend:** `GET /api/studio/books/{id}/chapters/{cid}/preview` returns `{state, durationSeconds, audioVersion, parts:[{index,durationSeconds}], sentences:[{id,start,end}]}`. `state` is the Chapter's narration state (`none`, `ready`, `stale`); `sentences` are the timings of all Parts shifted to Chapter time. With no audio, or a damaged narration record or timing file, it answers 200 with `state: "none"` and empty `parts`. Part audio is the existing `GET .../audio/{part}`, requested with `?v=<audioVersion>` (spec 018).
- **Reader:** `Reader` with the Listener's own font settings (`useReaderSettings`), no word lookup. A click on the text does nothing; selecting text and choosing "Listen from here" plays from the Sentence in which the selection begins (spec 035, which replaced the tap on a Sentence). The playing Sentence is highlighted and followed.
- **Player:** `usePlayer` and `PlayerControls` as in Hosting, with previous and next over the Book's **included** Chapters. Excluded Chapters are not in the Preview's navigation; opening one by URL shows its text with the note "Excluded from narration" and no player.
- **No audio:** the text is shown, no player is shown and a note says "This Chapter has no audio yet."
- **Stale audio:** the text and audio play, with a warning "The text changed after this audio was narrated; the highlight may not match." (Export only warns; Publish blocks, spec 004.)
- Preview never writes Progress, never touches Hosting and never changes the Book.

## Not in this slice

A whole-Book continuous playlist, Preview of a published copy on Hosting, offline use, Media Session integration.

## Acceptance

- Opening Preview on a narrated Chapter shows its text; Play plays the audio and the highlight follows; "Listen from here" on selected text jumps there (spec 035).
- A Chapter without audio shows text and no player; a stale one shows the warning.
- Go: `-race` clean, ≥80% coverage on new code. Web: ≥80% on touched files.

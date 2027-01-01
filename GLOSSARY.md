# Audiobook

A self-hosted audiobook app. A **Studio** turns uploaded ebooks into narrated audio with a **TTS Service** and publishes finished **Books** to a **Hosting** server, where **Listeners** read and play them on their phones.

## Language

### Content

**Book**:
One uploaded ebook (EPUB, PDF text, TXT or Markdown) together with its narration. It is the unit that is published.
_Avoid_: Title, publication, audiobook (as a noun for one item)

**Series**:
A named sequence of related **Books** ordered by a number (integer or decimal, such as `0.5`, `1`, `2`). **Hosting** and **Studio** derive previous and next **Book** links from a **Book**'s **Series** name and order rather than storing fixed cross-book IDs.
_Avoid_: Collection, franchise, sequel link

**Split Book**:
Creating one or more new **Books** in the **Studio** from chosen **Chapter** ranges of an existing **Book**, leaving the source **Book** untouched. Each new **Book** copies text, **Formatting**, metadata, **Cover** and **Narrator Voice**, generates its own **Introduction**, and starts with no narrated audio or **Publish** state.
_Avoid_: Slice book, fork book, extract archive

**Cover**:
The portrait image (2:3) shown for a **Book** in the **Studio** and the **Library**. It comes from the imported file or is chosen by the author, and is kept as a small JPEG.
_Avoid_: Thumbnail, artwork (outside lock-screen controls)

**Chapter**:
A text section of a **Book**, taken from its structure and editable in the **Studio**. The author chooses for each one: **Narrate**, **Text only** or **Leave out**.
_Avoid_: Section, track

**Narrate** (choice for a **Chapter**):
The **Chapter** is narrated and **Published**. Until its audio is ready it is published as text and marked **Audio later**.
_Avoid_: Include

**Text only**:
The **Chapter** is **Published** to be read and is never narrated, such as a foreword. Playback passes over it.
_Avoid_: Silent, muted

**Leave out**:
The **Chapter** is neither narrated nor **Published**. It stays in the **Studio**.
_Avoid_: Exclude, skip, hide

**Audio later**:
What a **Listener** sees at a published **Chapter** whose audio is not there yet. Playback stops before it.
_Avoid_: Pending, missing audio

**Introduction**:
A short **Chapter** at the start of a **Book** that names its title, author, translator and editor. The **Studio** writes it from the **Book**'s details until the author edits it. It is narrated and **Published**, but has no chapter number and is left out of an **Export**.
_Avoid_: Intro page, foreword (that is the book's own text), credits

**Split**:
Starting a new **Chapter** at a paragraph of an existing one, at the cursor, or at a heading inside a paragraph. Everything from that place on moves to the new **Chapter** and no text is lost. A heading or a short paragraph becomes the new **Chapter**'s opening heading and its title; a long paragraph stays in the text and only lends its first words as the title.
_Avoid_: Break, cut

**Search**:
Looking for paragraphs of one **Chapter** that match a regular expression in the **Studio**, to step through them or **Split** at all of them at once.
_Avoid_: Find, filter

**Fast View**:
A lightweight, virtualized read-only view of a large **Chapter** in the **Studio** that opens automatically instead of the rich-text editor so the browser stays responsive while the author uses **Search** and **Split** to break it into smaller **Chapters**.
_Avoid_: Preview mode (that is Studio Preview), lite editor

**Gap**:
A jump in the chapter numbers read from **Chapter** titles, such as "Chương 1544" followed by "Chương 1552". It usually means the earlier **Chapter** still holds the missing ones as headings inside its text.
_Avoid_: Hole, missing chapter

**Bulk Split**:
A **Split** applied to many **Chapters** in one step, at the headings found inside them. The **Studio** keeps one snapshot so the latest **Bulk Split** can be undone, with the title and the choice it changed.
_Avoid_: Mass split, auto split

**Reflow**:
Putting paragraph breaks into long paragraphs, only between two **Sentences**, after the author has seen them in a preview. No word or formatting changes. The **Studio** keeps one snapshot so the latest **Reflow** can be undone.
_Avoid_: Reformat, rewrap, paragraph split

**Version**:
The title and text of a **Chapter** as they were before one editing session. The **Studio** keeps the 10 newest per **Chapter** so the author can go back; they are never published.
_Avoid_: Revision, backup, draft

**Chapter Check**:
Looking through a whole **Book** for headings hidden inside its **Chapters**, whether or not there is a **Gap**, so the author can choose which ones to **Split** at. The **Studio** does it once when a **Book** is first opened and never splits by itself.
_Avoid_: Validation, auto-detect

**Spell Check**:
Fast offline check for spelling, invalid Vietnamese syllables, and common typo pairs across a whole **Book** or the open **Chapter** in the **Studio**. Never alters text by itself.
_Avoid_: lint, validation

**Context Proofread**:
Optional LLM-powered check of one **Chapter** in the **Studio** that suggests contextual spelling, diacritic, and OCR fixes without rewriting style or stripping **Formatting**.
_Avoid_: AI rewrite, auto-edit

**Book Dictionary**:
A **Book**'s own list of accepted words (such as character or place names) kept in `studio.db` so **Spell Check** does not flag them. Included in **Backup** and **Restore**, never **Published**.
_Avoid_: ignore list, glossary

**Studio Dictionary**:
Words accepted across every **Book** in one **Studio**, kept in `studio.db`.
_Avoid_: global ignore list

**Part**:
One audio file narrating a **Chapter**, or one slice of a long **Chapter**. A short **Chapter** has one **Part**; a long one is cut at a paragraph or sentence boundary into **Parts** of about 5 to 8 minutes.
_Avoid_: Segment, track, clip

**TTS Service**:
The separate program that turns text into speech for the **Studio**. It speaks the **Audiobook TTS API** or the OpenAI-compatible one; the **Studio** uses one **TTS Service** at a time.
_Avoid_: Engine, provider, backend

**Audiobook TTS API**:
The documented way the **Studio** talks to a **TTS Service** by default. Anyone can write a service for it.
_Avoid_: Native API, TTS protocol

**Narrator Voice**:
The single TTS voice chosen for a **Book** in the **Studio** and used for all of its **Parts**.
_Avoid_: Speaker, character voice

**Added Voice**:
A voice the author describes in the **Studio** by its code and language, because an OpenAI-compatible **TTS Service** does not list its voices.
_Avoid_: Custom voice (suggests a cloned one), manual voice

**Narration Job**:
One run of the **Studio** narrating some or all **Chapters** of a **Book**. Only one runs at a time. It is not kept across a restart.
_Avoid_: Task, render, batch

**Console**:
The live list of what the **Studio** is doing across all its work: imports, **Narration Jobs**, the TTS service, changes of the text, audio that was cleared, **Export**, **Publish** and errors. It is the tab of the bottom panel beside Problems. It is never kept on disk, so a restart empties it, and it never shows a secret.
_Avoid_: Terminal, log file, activity

**Narration Feed**:
The **Narration Job** entries of the **Console**: pieces of text waiting, being narrated, done or failed.
_Avoid_: Log, history, activity

**Pause**:
Stopping a **Narration Job** after the current piece of audio while keeping the finished pieces, so **Resume** continues where it stopped.
_Avoid_: Cancel, stop

**Resume**:
Starting the paused **Narration Job** again for the same **Chapters**; finished pieces are reused, not narrated twice.
_Avoid_: Retry, restart

**Narrate Again**:
Narrating a **Chapter** that already has audio, replacing it. The old audio stays until the new audio is complete.
_Avoid_: Redo, overwrite, regenerate

**Chunk cache**:
The synthesized passages of a **Book** kept in its `cache/tts/` folder (one folder per **Chapter**), so **Pause** and **Resume**, and narrating again with the same voice, do not ask the TTS service twice. Narrating a **Chapter** keeps only that run's passages. It is not part of the published **Book**.
_Avoid_: Temp files, synthesis cache

**Clear Audio**:
Deleting a **Chapter**'s narrated audio (its **Parts**, timings and record) and its **Chunk cache**, or the same for the whole **Book**, so the next narration starts clean. Never touches **Hosting**; what was **Published** stays until the next **Publish**.
_Avoid_: Reset, wipe, unpublish

**Contributor**:
A person credited on a **Book** with a role such as translator, editor or illustrator. The author is kept apart from **Contributors**.
_Avoid_: Credit (for a person), narrator (the **Narrator Voice** is a TTS voice)

**Credits**:
An optional free-text note on a **Book** for anything that is not a person with a role, such as the converter, the source link or the licence. It is not a **Chapter** and is never narrated.
_Avoid_: About, notes, front matter

**Export**:
Building a new EPUB file from a **Book**'s current text, metadata and **Cover** in the **Studio**. It is one-way: importing the file again makes a new **Book**. **Chapters** set to **Leave out** are not in it unless asked for.
_Avoid_: Re-export, save as, download (for a **Listener**'s offline copy)

**Preview**:
A read-only view of a **Book** in the **Studio**, shown the way a **Listener** sees it in the reader, before **Publish** or **Export**. It writes no **Progress**.
_Avoid_: Test mode, draft view

### Deployment

**Studio**:
The mode of the app run on the author's own computer, where **Books** are imported, edited, narrated and published. One **Studio** holds the **Books**; other computers open it in a browser. It is the only mode that talks to the TTS service.
_Avoid_: Editor, producer, generator

**Hosting**:
The mode of the app run on the self-hosted server, where published **Books** are read and played by **Listeners**. It never generates audio.
_Avoid_: Server, player, reader

**Backup**:
One file with whole **Books** from a **Studio**, made to keep them safe or to move them to another computer. It never holds settings or tokens.
_Avoid_: Export (that is an EPUB), sync, archive

**Restore**:
Putting the **Books** of a **Backup** into a **Studio**. A **Book** is replaced whole, never merged.
_Avoid_: Import (that makes a new **Book** from an ebook), sync

**Library**:
The set of published **Books** on **Hosting**.
_Avoid_: Catalog, shelf

**Storage**:
A named place where files of the **Library** physically live: the server's filesystem or an object storage service. **Hosting** can have several.
_Avoid_: Disk, bucket, backend

**Main Storage**:
The one **Storage** that keeps everything of every published **Book** except its audio: text, timings, **Cover** and the record of where the audio is. Without it there is no **Library**.
_Avoid_: Default storage, primary, text storage

**Audio Storage**:
The **Storage** that keeps all **Parts** of one **Book**, chosen when the **Book** is first **Published**. When it cannot be reached, the **Book** can still be read but not played. It may be the **Main Storage**.
_Avoid_: Secondary storage, media server

**Move Audio**:
Copying all **Parts** of a published **Book** to another **Storage**, which then becomes its **Audio Storage**. Text and **Progress** stay as they are. An **Admin** does it on **Hosting**.
_Avoid_: Migrate, transfer, sync

**Publish**:
Pushing a **Book** from the **Studio** to **Hosting**, sending only the files that changed. One **Chapter** with audio is enough; publishing again adds the audio made since.
_Avoid_: Sync, upload, deploy

**Pairing**:
Connecting one **Studio** to **Hosting** with a **Pairing Code**, so it may **Publish**. It ends when the **Studio Token** expires or is revoked.
_Avoid_: Login, registration, sync

**Pairing Code**:
The short code an **Admin** creates on **Hosting** and enters in the **Studio**. It works once and only for 5 minutes.
_Avoid_: Password, token, PIN

**Studio Token**:
The secret **Hosting** gives one **Studio** at **Pairing**, sent with every **Publish**. It can be revoked without touching other **Studios**.
_Avoid_: API key, session, **Pairing Code**

### Listening

**Listener**:
A person who signs in to **Hosting** through the identity provider and has their own listening progress.
_Avoid_: User (ambiguous with the author), account

**Admin**:
A **Listener** allowed to use a **Studio** that has sign-in, connect **Studios** to **Hosting** and revoke them, remove **Books** from it, and see the other **Listeners**. Granted by the identity provider's role claim or, when the token has none, by the admin email list.
_Avoid_: Owner, superuser

**Basic**:
A **Listener** who can read and play **Books** and keep their own **Progress**. Granted by the role claim or the allowed email list.
_Avoid_: Member, regular user

**Formatting**:
Bold, italic and line breaks kept as **Marks** beside a **Chapter**'s plain text, and the quote and scene break kinds of paragraph. It never changes the words, a **Sentence**'s identity or whether audio is Outdated.

**Scene break**:
A paragraph without text that separates two scenes, shown as "⁂". It is not narrated.

**Sentence**:
The smallest unit of **Chapter** text, narrated as one piece of audio and highlighted while it plays. **Progress** is anchored to a **Sentence**.
_Avoid_: Line, cue

**Unpublish**:
Removing a **Book** from **Hosting** on purpose, from the **Studio** or by an **Admin** on **Hosting**. The **Studio** keeps its copy, and **Progress** and **Bookmarks** apply again when the **Book** is **Published** again. Deleting a **Book** in the **Studio** never does this. **Hosting**'s Admin page calls it "Delete".
_Avoid_: Delete (except on that page), take down

**Progress**:
A **Listener**'s place in a **Book**, kept per **Listener** on **Hosting**.
_Avoid_: Bookmark, position

**Bookmark**:
Words a **Listener** selected in a **Chapter** and kept to come back to, on all of their devices. The same words at the same place are one **Bookmark**. It is not **Progress**: making or opening one does not move the **Listener**'s place.
_Avoid_: Highlight, note, favourite

**Listening Session**:
The one **Chapter** open for listening on **Hosting**, with its audio and **Progress**. It goes on while the **Listener** visits other pages, until they close it.
_Avoid_: Queue, now playing

**Stopped Place**:
The point in a **Book** where audio actually stopped, part of a **Listener**'s **Progress**.
_Avoid_: End position

**Last Interaction Place**:
The point in a **Book** where the **Listener** last touched the app (play, pause, seek, choosing a **Chapter**), part of **Progress**. Audio that goes on to the next **Chapter** by itself does not move it. Resuming after a sleep timer or unattended stop offers this place first.
_Avoid_: Bookmark, last touched

**Sleep Timer**:
A **Listener**'s request to stop playback after a set time or at the end of the **Chapter**, with a fade-out.
_Avoid_: Auto-off

**Unattended Cap**:
The limit on playback with no interaction (default 60 minutes) after which audio pauses even without a **Sleep Timer**.
_Avoid_: Idle timeout

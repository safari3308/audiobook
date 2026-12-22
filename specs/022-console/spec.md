# Spec 022: Console

Studio only. Follows ADR-0008. It needs only spec 019 and can be built at any time. The Narration Feed (specs 012 and 017) becomes a part of it.

## Why

Only narration reports what it does. An import, a Publish, an Export or trouble with the TTS service leaves a short message on one page, or nothing. When something fails, the author cannot see what happened before it.

## Behaviour

### A. The panel

- The Narration tab of the bottom panel becomes **Console**. Problems stays a separate tab: it lists what is wrong in the Book now, and the Console lists what happened.
- While a Narration Job runs or is paused, the job line stays at the top of the Console with progress, "Narrating now", and Pause or Resume.
- Below it is one list, oldest first. A row has the time, a level (Info, Warning, Error) as icon and word, the source, the message, and the Chapter as a link when there is one. A row with details opens to show them.
- The list follows new rows only while it is scrolled to the end. Otherwise "12 new entries" leads there.
- **Filters:** source, "Warnings and errors only", and "This Book" (on by default) or "All Books". Entries without a Book, such as TTS trouble, always show. The filters are remembered in the browser.
- **Copy** puts the shown rows on the clipboard as plain text, for a bug report. **Clear** empties the Console in all open tabs and does not touch a running job.
- The Console never opens by itself. A new error shows a count on the closed panel's line until the Console is opened.
- Screen readers hear new errors only, not every row.

### B. What is reported

| Source | Entries |
| :-- | :-- |
| Import | started, finished (Chapters found), failed with the reason |
| Narration | as today: job started and ended, passage started and done, Chapter done or failed |
| TTS service | became unreachable, reachable again, refused the token, a passage tried again |
| Text | Split, Merge, Bulk Split, Undo, Reflow, Delete Chapter, a Version restored, Introduction rewritten |
| Audio | audio cleared, cache cleared |
| Publish | started, checked, files to send and already there, finished with the size, each retry, failed with the reason |
| Export | EPUB made with its size, failed |
| Studio | started with its version, a request that failed inside the server |

- Autosaves, page loads and status polls are not reported. A Publish does not report every file.
- A state is reported when it changes, not each time it is checked: a TTS service that stays away for an hour gives one entry, and one when it is back.

### C. Limits

- Entries are in memory only and gone after a restart (ADR-0008). The first entry afterwards is "Studio started".
- The newest 200 passage entries and the newest 800 others are kept, so a long Narration Job cannot push out a failed Publish.
- Entries stay after a job ends. The feed's present rule of clearing itself after 10 minutes goes away.
- A message is at most 500 characters and its details at most 4,000.

### D. Secrets

- No entry holds a token, key, password, cookie or authorization header, nor a URL's user name, password or query.
- Entries are built from typed fields, never from a copied request or header. An error text from outside goes through one function that removes the configured secrets, "Bearer …" values and those URL parts, before it is stored.
- The text of the Book appears only as the passage being narrated, as today.

## Server

- One package holds the entries and hands them to the open tabs; Narration, Import, Publish, Export and the TTS client report to it. A report never blocks or fails the work it describes.
- An entry has: number, time, level, source, kind, Book, Chapter, values for the message, and details. The web app turns kind and values into a sentence in the author's language; the server sends no translated text.
- The stream of ADR-0006 carries the entries. A reconnect sends what was missed. After a restart the numbers start over, so the stream names the run of Studio and a tab with an old run loads the list anew.
- Existing listeners that use the stream to refresh the page keep working.
- Hosting has no Console and no such endpoint.

## Out of scope

Keeping entries on disk, a copy of the process output, search in the text, Hosting's activity, notifications of the operating system.

## Acceptance

- Each source in the table has a test that a success and a failure make the right entry, with the right Book.
- Secret test: with known values for the TTS token, the publish token and a URL with a password, force every failure and search the stream, the list and the copied text for them. None is found.
- A Narration Job over 2,000 passages keeps an earlier failed Publish in the Console, and memory stays within the limits.
- A slow or closed tab never delays narration. Tests run with the race detector.
- Restart Studio with a tab open: the tab shows the new list without repeated or missing entries.
- 1,000 entries scroll smoothly; the whole Console works by keyboard; English and Vietnamese strings with none missing.

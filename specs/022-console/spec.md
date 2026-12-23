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

## Decided while building

- **Stream.** Every connection, also a reconnect, gets the whole list (`snapshot` with the run of Studio), then each new `entry`. This covers "sends what was missed", and also a restart, a Clear and a tab that fell behind.
- **Limits.** Chapter results (done or failed) count among the 800 others but give way first once there are more than 200 of them, or 2,000 of them would push out a failed Publish. A passage tried again counts as a passage entry.
- **Also reported:** a Publish that was cancelled or refused because the Book is already on Hosting (not confirmed), Unpublish and its failure, an import or a download of an EPUB that was given up, and clearing that failed. A refusal because a job is already running, an import included, is answered on the page and is not an entry, except for changes of text: every one of those is a Warning.
- **Failed requests** are the ones answered with status 500, and panics. A failure its source has already reported (Import, Text, Publish, Audio) is not reported a second time. The same route with the same reason is reported once a minute.
- **TTS service.** The first good answer after a start is not news. A refused token stays until a request with the token succeeds. Only the liveness check, a refused token and a request that got no answer count against the service: an error answer for the voice list does not. Requests overlap, so a failure is dropped when the service answered after that request started, and an answer is dropped when a failure was found after it started. A liveness check that merely ran out of time says nothing while a synthesis is waiting, so a hanging service is then noticed when the synthesis times out; a refused or reset connection is noticed at once. The state is learned from requests Studio makes anyway; nothing checks in the background.
- **Secrets.** A configured secret of fewer than 4 characters is removed only where its place gives it away (a header, a `key=value`, a URL): removing it everywhere would blank out ordinary text. Of 4 or 5 characters it is removed as a whole word. Of an answer of the TTS service to a synthesis only the messages are kept, and nothing that repeats the text sent.
- **New errors** are counted per Book, in the same scope as the Book filter, until the Console is on screen. The browser remembers what was seen.
- **Import entries** show in every Book also with "This Book": an import starts before there is a Book.
- **After Clear** a running job keeps its line and "Narrating now"; only the list is empty.
- **Screen readers** hear the message and the Chapter of a new error, also when the same error happens again.
- **The list** starts over after a restart of Studio, follows again when all rows fit, and gives up the focus on a click elsewhere.
- **Resume narration** in the Console is off when the bar's Resume is off.
- **Links.** A Chapter of this Book that was deleted shows as plain text. A Chapter of another Book links to its address, where a missing Book or Chapter shows the usual message.

## Out of scope

Keeping entries on disk, a copy of the process output, search in the text, Hosting's activity, notifications of the operating system.

## Acceptance

- Each source in the table has a test that a success and a failure make the right entry, with the right Book.
- Secret test: with known values for the TTS token, the publish token and a URL with a password, force every failure and search the stream, the list and the copied text for them. None is found.
- A Narration Job over 2,000 passages keeps an earlier failed Publish in the Console, and memory stays within the limits.
- A slow or closed tab never delays narration. Tests run with the race detector.
- Restart Studio with a tab open: the tab shows the new list without repeated or missing entries.
- 1,000 entries scroll smoothly; the whole Console works by keyboard; English and Vietnamese strings with none missing.

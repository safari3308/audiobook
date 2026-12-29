# ADR-0014: The Audio of a Book May Live in Another Storage

- **Status:** Accepted
- **Date:** 2026-12-29
- **Amends:** ADR-0005 ("one backend at a time")

## Context

Free object storage (20 GB) is too small for the audio of long **Books**, and the author has a NAS at home that can run an S3-compatible server. **Hosting** stays on a cloud server. A NAS at home is offline more often than a cloud service. In a measured **Book** the audio was about 99% of the package (421 MB, against 4.6 MB of text and timings).

## Decision

- **Hosting** has one **Main Storage** and any number of named further **Storages**. The **Main Storage** keeps the record (`books/<id>/book.json`), text, timings and **Cover** of every **Book**. All audio of one **Book** is in one **Audio Storage**, which may be the **Main Storage**.
- The record names the **Audio Storage** in `audioStorage`; without it, it is the **Main Storage**. Records from before stay valid. Publishing and moving audio still end in one atomic PUT of the record.
- Several **Storages** need `s3` for all of them. With `fs` there is one **Storage**, as before.
- The author chooses the **Audio Storage** at the first **Publish**. Later ones use the same. Only **Move Audio**, an **Admin** action on **Hosting**, changes it.
- **Hosting** needs only the **Main Storage** to start. An **Audio Storage** that is unreachable or no longer configured costs the playback of its **Books**, not their text.
- A limit per **Storage** is configured, because S3 has no call for free space. **Hosting** adds up object sizes.
- Each **Library** has an id, kept in its **Main Storage** and written to every **Audio Storage** it uses. **Hosting** deletes nothing in an **Audio Storage** that carries another id or none.
- Next to the id the bucket keeps the name of the **Storage** it is, because records find their audio by that name. A bucket configured under another name, or a second time under another address, is not used or cleaned; a **Storage** cannot be renamed. While a record names a **Storage** that is not configured, no **Audio Storage** is cleaned.

- An **Unpublish** frees the space of the **Book** at once: its files are listed in the **Main Storage** and deleted whatever their age, unless something else uses them. The 7 days of ADR-0005 stay for uploads that were never committed.

Alternatives rejected:

- **Whole Books in one Storage or another:** a NAS that is off would take the text away too, and **Hosting** would need a copy of its records.
- **Spreading one Book over several Storages, or overflowing by itself:** nobody could say what stops working when one is off.
- **Mirroring:** needs the space that is missing. The **Studio** holds the original.
- **Hosting relaying the audio of a private NAS:** the NAS would need no public name, but every byte would pass through the small server, against ADR-0005.
- **Settings and keys entered on the Admin page:** credentials come only from the environment (Constitution V).

## Consequences

- An **Audio Storage** needs a public HTTPS name, because phones and the **Studio** connect to it directly. Its owner's upload bandwidth limits playback.
- A **Book** whose audio is in an unreachable **Storage** cannot be published again, not even to correct text: **Hosting** cannot check that its audio is complete.
- An older **Hosting** ignores `audioStorage` and looks for the audio in the **Main Storage**. Going back to an older version needs the audio moved back first.
- Pointing **Hosting** at a wrong or empty **Main Storage** cannot delete the audio elsewhere, because the ids differ.

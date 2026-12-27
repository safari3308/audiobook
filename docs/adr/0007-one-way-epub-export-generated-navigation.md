# ADR-0007: EPUB Export Is One-Way and Its Navigation Is Generated

- **Status:** Accepted
- **Date:** 2026-12-21

## Context

Studio imports EPUB, keeps only the **Book** folder (ADR-0002) and drops the source file. Edits (Splits, titles, excluded **Chapters**) live only in that folder. The author wants an EPUB of the edited text. Imported books can hold a **Chapter** that is only a list of other **Chapters** and goes stale as soon as the **Chapters** change. Some books have thousands of **Chapters**.

## Decision

**Export** builds a new EPUB 3 file, text only, from the current manifest and **Chapter** files. It is one-way: importing that file makes a new **Book** and never updates the old one.

- **Navigation is generated, never stored.** `nav.xhtml` is derived at export time from the exported **Chapters** in manifest order, grouped in ranges of 100. An imported index **Chapter** is not special; excluded **Chapters** are skipped by default, so it drops out.
- One XHTML file per **Chapter**, written to the zip as a stream so memory stays flat for thousands of **Chapters**. Packing several **Chapters** per file is the fallback if a real reader shows the spine is the bottleneck.
- Metadata comes from the manifest: title, author, language, **Cover**, **Contributors** (`dc:contributor` with a MARC role) and **Credits** (a front page, absent when empty).
- Export warns, never blocks, when a **Chapter**'s audio is older than its text, and when the title contains "Created with". Publish still blocks on stale audio, as spec 004 requires, because Hosting must never serve audio that does not match its text (since spec 033 such a **Chapter** may go out as text instead, and audio of an earlier voice with unchanged text is allowed); an EPUB has no audio.

Alternative rejected: keeping the source file and patching it on export (the file is not stored, and edits are structural).

## Consequences

- Split, merge, rename and exclude show up in the next Export with no extra step.
- There is no round trip; edits made in another EPUB tool are imported as a new **Book**.
- The importer fills **Contributors** and **Credits** from `dc:contributor`, `dc:publisher` and `dc:description`; text that only sits inside a **Chapter** is not detected.

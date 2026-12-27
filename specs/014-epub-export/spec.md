# 014 — EPUB Export, Contributors and Credits

Spec 033 replaces "Exclude" with the choice Narrate, Text only or Leave out. An Export contains Narrate and Text only Chapters; `includeExcluded` adds those set to Leave out. Text only Chapters are not counted in the `stale-audio` warning.

The author edits a Book (Splits, titles, excluded Chapters) but cannot get the result out as an EPUB. This slice adds **Export** (ADR-0007) and the two metadata fields an EPUB needs to credit people properly: **Contributors** and **Credits** (GLOSSARY).

## Metadata

- `Manifest.contributors`: up to 20 `{name, role}`. `name` is 1–200 characters after trimming; `role` is one of the MARC relators `trl` translator, `edt` editor, `ill` illustrator, `com` compiler, `pbl` publisher, `ctb` contributor (the default).
- `Manifest.credits`: free text, at most 4,000 characters, trimmed. Never narrated, never a Chapter.
- Set with `PUT /api/studio/books/{id}`: the existing `title`, `author`, `language` plus optional `contributors` and `credits`. A request that omits them keeps what the Book has; an empty array or string clears.
- The importer fills them from an EPUB's `dc:contributor` (role from `opf:role` or an EPUB 3 `role` refinement, else `ctb`), `dc:publisher` (role `pbl`) and `dc:description` (Credits). Nothing is read from Chapter text.
- The metadata form shows a Contributors list (name, role, add and remove) and a Credits text area.

## Export

- `GET /api/studio/books/{id}/export/check?includeExcluded=0|1` → `{chapters, warnings:[{code, count?}]}`. Warning codes: `stale-audio` (with the number of exported Chapters whose audio is older than their text; only when narration is available) and `created-with-title` (the title contains "Created with").
- `GET /api/studio/books/{id}/export.epub?includeExcluded=0|1` streams an EPUB 3 with `Content-Type: application/epub+zip` and a `Content-Disposition` filename from the title. It answers 400 when no Chapter would be exported.
- Content: one XHTML per exported Chapter in manifest order (headings as `h2`/`p`, Sentences joined by a space); the Cover when present; a Credits page first in the spine when Credits is not empty (marked with a `audiobook:credits-page` meta; an import skips only such pages and reads Credits from `dc:description`); metadata `dc:title`, `dc:creator`, `dc:language`, `dc:contributor` with its role as an EPUB 3 `role` refinement (`marc:relators`), `dc:description` (Credits, so an import fills it again), `dc:identifier` (`urn:audiobook:<id>`), `dcterms:modified`.
- **Navigation** is generated: `nav.xhtml` lists the exported Chapters in order, grouped in ranges of 100 (`1–100`, `101–200`, …, heading-only `span` entries, so a range never retitles a Chapter) when there are more than 100; no grouping otherwise. An excluded Chapter (such as an imported index) is not exported unless `includeExcluded=1`.
- The zip is written as a stream, `mimetype` first and stored; memory stays flat for thousands of Chapters. All text is XML-escaped; control characters are dropped.
- Export reads the Book only. Nothing is written, no Progress, no Hosting call.
- It works while a narration job runs.

## Studio UI

- A fourth Inspector tab **Export**: a checkbox "Include chapters excluded from narration", the count of Chapters that will be exported, the warnings (stale audio, "Created with" title) and a Download button (a link; no JavaScript download). The count and warnings refresh when the checkbox or the Book changes.

## Not in this slice

Packing several Chapters per file, images inside Chapters, an Export progress bar or SSE events (the stream starts at once), round-trip import, saving the Export anywhere but the browser's download.

## Acceptance

- Exporting a Book and importing the EPUB again yields the same Chapter titles and text.
- A 3,000-Chapter Book exports without loading all Chapters at once.
- `epubcheck`-level structure: mimetype first and stored, container.xml, OPF with manifest and spine, nav with `epub:type="toc"`. (epubcheck itself is not run in CI.)
- Go: `-race` clean, ≥80% coverage on new code. Web: ≥80% on touched files.

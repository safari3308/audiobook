# ADR-0009: Formatting Is Stored Beside the Plain Text

- **Status:** Proposed (with spec 023)
- **Date:** 2026-12-22

## Context

A **Chapter** is stored as paragraphs of **Sentences** in plain text (ADR-0002). Sentence ids, **Progress**, the narration record, search and the TTS service all depend on this text. The author wants bold, italic, quotes, scene breaks and line breaks, without making narrated audio outdated and without losing older **Hosting** installations.

## Decision

A Sentence keeps its full plain text and may have a list of marks with positions in it, counted in Unicode code points. Quotes and scene breaks are paragraph kinds; a scene break has no Sentences. Ids and the text hash ignore formatting.

Alternatives rejected:

- **HTML in the text:** every reader would have to parse and clean it, ids would change with formatting, and markup from a source file could reach a **Listener's** page.
- **The editor's own document format:** it ties the **Book** package to one library and its versions.
- **A second, formatted copy of the text:** the two copies can disagree.

## Consequences

- A reader that does not know marks shows the right words without formatting.
- Every operation that changes text must move the marks with it, and this needs property tests.
- Books imported before spec 023 have no formatting, because the source file is not kept.

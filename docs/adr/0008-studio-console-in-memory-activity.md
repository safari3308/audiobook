# ADR-0008: The Studio Console Shows All Activity, in Memory Only

- **Status:** Accepted
- **Date:** 2026-12-22

## Context

ADR-0006 limits the live feed to a **Narration Job** and says it is not a log. The author wants one place that shows everything the **Studio** does, including imports, TTS service trouble, **Export**, **Publish** and server errors. Today most of that work reports nothing after the request ends.

## Decision

The **Narration Feed** becomes one source inside a **Console**. Studio code reports activity as typed events with a source and a level, sent over the existing SSE stream of ADR-0006. Events are written for the author; they are not a copy of the process's standard output. They are kept in memory only, and tokens and keys never enter an event.

Alternatives rejected:

- **Keep the feed to narration only:** the author still has no view of publish, export or TTS failures.
- **Mirror standard output:** little is written there today, it is not written for the author, and it could carry secrets.
- **Keep the Console on disk:** it adds rotation and clean-up for data whose lasting results already live in the **Book** package and in the Problems list.

## Consequences

- Import, Export, Publish and the TTS client must report events; this is server work, not only a new panel.
- An entry holds a kind and values; the web app makes the sentence. Every string passes one entrance that removes the configured secrets and, from texts that came from outside, credentials and URL parts.
- The newest 200 passage entries and 800 others are kept. Within the 800, Chapter results give way first: a long job would otherwise push out an earlier failure.
- A restart empties the Console. Problems stays a separate list because it is derived from the Book's state and survives a restart.

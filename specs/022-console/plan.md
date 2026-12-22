# Plan 022

1. **Package `internal/activity` (Go, tests first).** Move the ring, sequence and subscriber logic out of `internal/narrate/feed.go`, with the two quotas, the run id and the removal of secrets. Property test for order and quotas.
2. **Narration.** `narrate.Feed` reports through it. Event kinds and the job snapshot stay as they are, so the web code for the job line does not change.
3. **Sources.** Import, Text, Audio, Export, Publish, TTS reachability, failed requests. Each package gets a small reporting interface and never imports `activity` types of another source.
4. **Stream.** `studio_events.go` sends the entries and the run id; Clear stays.
5. **Web.** A hook keeps the entries, filters and unread count; a pure function turns an entry into a sentence; the Console list is windowed. The Narration tab's code moves into it.
6. i18n and vi strings, ADR-0006 and ADR-0008 notes, glossary, roadmap, real-browser check.

## Decisions

- **Kinds and values, not sentences.** The author can switch language and old entries follow. The Narration Feed already works this way.
- **Two quotas in one list.** One limit for all would let passages push out everything else. Rejected: one list per source, which would lose the order between sources.
- **Changes of state only.** `useTtsStatus` asks regularly; reporting each answer would fill the list.
- **Secrets are removed at the entrance.** Removing them on output could miss one of the ways out (stream, list, copy).
- **Autosaves are left out.** The toolbar already shows them, and they would be the most frequent entry.

## Risks

- Reports inside a lock can deadlock with a subscriber. The present feed never blocks on a full queue; keep that and test it.
- Tests that count feed events may break when other sources report; filter by source.

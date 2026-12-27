# Spec 009: Dictionary Lookup (Hosting reader)

- **Issue:** #9
- **Roadmap slice:** 8

> **Changed by spec 035:** the "Look up words" toggle and the tappable words of the Goal and FR-6 are gone. A Listener selects the words and chooses "Look up" in the menu at the bottom, which is offered when the words pass the rule of FR-2. A tap on the text does nothing.

## Goal

While reading, a Listener turns on "Look up words", taps a word and sees its definitions without leaving the page. Hosting asks a public dictionary on the Listener's behalf, so the Listener's browser never contacts it and the answer is cached.

## Sources (decided here)

- **English** (`lang=en`): `https://api.dictionaryapi.dev/api/v2/entries/en/<word>`.
- **Vietnamese** (`lang=vi`): English Wiktionary, `https://en.wiktionary.org/api/rest_v1/page/definition/<word>`, section `vi`. Definitions are therefore written in English. A Vietnamese-to-Vietnamese source is left for a later offline option (Kaikki dumps).

Both are free and need no key. Only the looked-up word is sent, with a generic `User-Agent`; nothing identifies the Listener.

## Functional Requirements

- **FR-1 Route:** `GET /api/dictionary?lang=<en|vi>&word=<text>` in Hosting only, for any signed-in Listener (same guard as the library). Studio answers `404`. Answers: `200 {"entry": Entry}`, `404 {"error"}` when the source has no definition, `400` for a bad query, `429` when Hosting's upstream budget is used up, `502` when the source cannot be reached and nothing is cached.
- **FR-2 Word:** NFC, lower-cased, trimmed of punctuation and quotes. English: one word of letters, marks, digits, `'`, `’` or `-`, at most 48 characters. Vietnamese: one to three syllables separated by single spaces (words such as "con mèo" are two syllables), at most 48 characters. Anything else, including text without a letter, is `400`.
- **FR-3 Entry:** `{word, lang, source, phonetic?, meanings: [{partOfSpeech, definitions: [string], example?}]}`; at most 6 meanings with 4 definitions each; plain text (tags removed, entities decoded, whitespace collapsed); definitions of 400 characters or fewer.
- **FR-4 Cache:** results are kept in `<data-dir>/dictionary.db` (SQLite) by language and word: 30 days for a found word, 1 day for a missing one. When the source fails, a stale found entry is served (with `Cache-Control: no-store`) rather than an error; an expired "no definition" is not. Expired rows are removed hourly and the cache is capped at 100,000 rows. Concurrent requests for one word share one upstream call.
- **FR-5 Limits:** each Listener may look up 20 words in a burst, then one every 2 seconds (`429` beyond). Hosting makes at most 5 upstream calls per second with a burst of 10, 8-second timeout, 1 MiB response limit, no redirects to another host, fixed hosts only (the word is URL-escaped into the path).
- **FR-6 Reader:** a "Look up words" toggle on the listen page. While on, each word of the Chapter text is tappable and opens a panel with the word in an editable field (so a Vietnamese phrase can be completed), the definitions and the source. Taps on the text between words still seek the audio. The panel can be closed; the audio keeps playing. Offline, signed-out and failed lookups show a short message.
- **FR-7 i18n:** all strings in `en` and `vi`.

## Out of scope

Offline dictionary packs, saved words, pronunciation audio, lookups from Studio.

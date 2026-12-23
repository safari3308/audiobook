# Tasks 020

- [x] A. `SaveText`: base version, unchanged Sentences, no write without a change, title and heading; property tests
- [x] B. Versions: keep, limit, restore, restart, delete; not in Publish or Export
- [x] C. Split at the cursor with its own exact Undo
- [x] D. Editor with paragraph and heading, paste as plain text, round-trip test
- [x] E. Autosave, states in the toolbar, flush before other actions, question before leaving, conflict
- [x] F. Title line with Read title aloud; Introduction; find and "Split at all matches" on the editor
- [x] G. Commands and paragraph handle, by mouse and keyboard
- [x] H. Versions page with marked changes and Restore
- [x] I. Remove the old paragraph editor, its endpoints and the waiting rules of spec 024
- [x] J. i18n and vi strings (0 missing), glossary, ADR-0002, roadmap, gates and coverage
- [x] K. Real check: Telex and VNI typing, largest Chapter, stopped Studio, two tabs, 1024 px
  - Real Vietnamese typing with Telex and VNI was checked. The rest was checked in a real browser with a fake TTS service, including three editing sessions with an exact restore, the Introduction, "Split at all matches", both conflict choices, very long titles at 1024 px and typing speed, with and without Find.
- [ ] L. Keyboard-only pass over every action (the main ones were done)

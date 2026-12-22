# Tasks 018

- [x] A. Parse the manifest once per `Chapters()` call + test; timings before and after
- [x] B1. Server: voice-changed flag on a paused job; 409 on PUT voice during a job
- [x] B2. Web: Resume hidden after a voice change, Narrate all primary, job text
- [x] B3. Web: state pill on its own line, taller rows
- [x] B4. Web: outdated banner + Narrate them now, job-end text, save-first for Narrate again, reload when a job ends, 409 alert
- [x] B5. Web: Preview wording, Narrate all tooltip
- [x] C1. Per-Chapter cache folder, flat fallback, prune on finish, remove on Chapter delete
- [x] C2. Server: storage, clear audio (Book, Chapter), clear cache; 409 guard; traversal checks
- [x] C3. Web: Narration tab storage controls, Chapter page clear button, inline confirm, refresh
- [x] D. i18n extract and vi strings (0 missing), gates and coverage, roadmap row 17 done
- [x] E. Real check with the fake TTS service and the 2,010-Chapter data dir
- [x] F. Audio revalidated and versioned URL, so new audio replaces the old one in the browser

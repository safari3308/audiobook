# Plan 036

- One rule in `internal/narrate` (`voice.go`) says which spellings a voice has. Chapter states, the Studio
  Preview, the paused job, the cache lookup, clearing a Chapter and publish readiness all ask it.
- The rule is off for a service with a cache scope (the OpenAI-compatible API): its codes are typed by the
  author, and Vocadock does not speak that API.
- A passage found under the old spelling keeps its key, so no file is copied or renamed.
- Records keep the spelling they were made with; the next narration of a Chapter writes the new one.
- The web app already shows an unlisted voice as not available; a test pins it for the old spelling.

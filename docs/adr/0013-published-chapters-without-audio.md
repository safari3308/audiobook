# ADR-0013: A Published Chapter May Have No Audio

- **Status:** Accepted
- **Date:** 2026-12-27

## Context

Until spec 033 every published **Chapter** had at least one **Part**, and "Exclude" meant neither narrated nor published. A long **Book** could not be heard before all of it was narrated, and side matter could not be read at all. The new states have to be stored in the **Book** folder, which older **Studios** and **Backups** read, and in the published manifest, which **Hosting** decodes strictly and installed readers keep offline.

## Decision

- **Published manifest:** a **Chapter** without **Parts** has `noAudio`, either `"later"` or `"never"`. A **Chapter** has either **Parts** or `noAudio`, never both and never neither. The field is absent for a **Chapter** with audio, so a **Book** with all its audio is published exactly as before.
- **Book folder:** `excluded` stays and `textOnly` is added. **Text only** is `excluded: true, textOnly: true`; `textOnly` without `excluded` counts as **Narrate**.

Alternatives rejected:

- **Only an empty list of Parts:** a **Listener** could not tell "later" from "never", and playback has to stop at one and pass over the other.
- **One new field with three values in the Book folder:** an older **Studio** would ignore it and narrate or publish what the author left out.
- **A format version:** nothing else needs one, and an older **Hosting** already refuses the unknown field.

## Consequences

- **Hosting** is updated before the **Studio**. An older **Hosting** refuses the commit and keeps the **Book** it has; the **Studio** says that **Hosting** needs an update.
- An older **Studio** treats **Text only** as **Leave out**, and the choice is lost when it saves the **Book**.
- Code that reads `excluded` as "is not narrated" stays right. Code that means "is not published" has to look at `textOnly` too.

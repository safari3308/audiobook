# Spec 026: First-Run Setup

Studio only. Hosting keeps taking every setting from flags and environment, and never reads the files described here.

## Why

`audiobook` without flags stops with "mode is required". The author has to load three variables by hand before each start. The default data folder is `./data`, so Studio started from another folder shows an empty list of Books, and the real Books sit inside the source checkout, where a clean-up command or a new clone deletes them.

## Behaviour

### A. The folder

```text
~/.audiobook/        0700
├── config.json      0600: settings and tokens
└── data/            0700: books/
```

- This is the default for Studio. Hosting still defaults to `./data`, and `/data` in its image.
- The leading dot only hides the folder in Finder. It is not a backup; the README says to back the folder up, and that a backup holds tokens and must stay private.

### B. Starting without flags

- With no `--mode` and no `AUDIOBOOK_MODE`, the app runs as Studio. Hosting must be asked for by name.
- When Studio starts in a terminal (input and output both are one) and there is no `config.json`, it asks the questions below, saves the answers and starts. Later starts ask nothing.
- Without a terminal it never waits for an answer: it uses what it has and the defaults. A job in the background cannot read the terminal and counts as having none.
- Without a terminal and without a `config.json`, when `~/.audiobook/data` has no Books and `./data` has some, Studio uses `./data` and prints one line that recommends `audiobook setup`. An update must never show an empty list instead of the author's Books.
- `audiobook setup` asks the same questions again and does not start Studio. Present values are the defaults. A running Studio uses them after a restart. Without a terminal it fails with a clear message.
- Interrupting the questions saves nothing.

### C. The questions

| Question | Default |
| :-- | :-- |
| Folder for the Books | `~/.audiobook/data` |
| TTS service address | `http://127.0.0.1:8000` |
| TTS token | empty |

- Enter accepts the default. What is typed for the token is not shown. A saved token is announced as "saved, Enter keeps it" and never printed; typing `-` removes it.
- The questions are in English, like the rest of the terminal output.
- When the answers are complete, the app asks the TTS service for its information. If that fails it says whether the service was unreachable or refused the token, and offers to enter the values again or save them anyway. Studio works without the TTS service until something is narrated.
- When `AUDIOBOOK_TTS_URL`, `AUDIOBOOK_TTS_TOKEN` or `AUDIOBOOK_DATA_DIR` is set, the app names the variables, without a token's value, and asks once whether to save them. On yes they become the answers. This is the only way an environment value gets into the file.
- The Hosting address and token are not asked for. Spec 027 sets them in the Publish drawer. Until it is built they come from the environment, as now.
- At the end the app prints where it saved the settings.

### D. Books in the old folder

- On the first run, when `./data/books` has Books and the chosen folder has none, the app copies them to the chosen folder and says so.
- It checks first that no Studio answers on its address and that there is enough free space. It copies into a temporary folder beside the target, compares every file by size and SHA-256, and only then moves the copy into place. After a failure or an interruption the target is as it was, the settings are not saved, and the next start asks again.
- The old folder is never changed or deleted. The app prints its path and says that it is no longer used.
- When both folders have Books, nothing is copied. The app says so and uses the chosen folder.
- When `--data-dir`, or an `AUDIOBOOK_DATA_DIR` that was not saved, names the old folder, nothing is copied: that folder stays in use, and the app says so.
- The copy is moved into place only when the target is still empty at that moment. A Book written there during the copy stays, and the copy stops.
- The app says that the Books were copied only after the settings are saved.
- When there are settings, the folder in use has no Books and `./data` has some, Studio prints one line with the way out. Nothing is copied without a question.
- Choosing another folder in a later `audiobook setup` copies nothing; the app says that the Books stay in the old one.

### E. Which value counts

- Flag, then environment, then `config.json`, then the default, for each setting on its own.
- A saved token is sent only to the address it was saved with. When another address comes from a flag or the environment, the saved token is left out and Studio says so at the start.

### F. When something is wrong

- **The file is not valid:** Studio stops, names the file, the line and the setting, and changes nothing. The message never quotes the file, which may hold a token.
- **Others can read the file:** Studio sets it to `0600` and prints one line.
- **No home folder:** Studio stops and asks for `--data-dir`.
- The file is written to a temporary file and renamed. Each writer reads it again just before writing and changes only its own settings, so `audiobook setup` and a running Studio do not undo each other.

### G. Install

- `make install` builds the app and puts it in `~/.local/bin` (`PREFIX` changes this). It says so when that folder is not on `PATH`. Then `audiobook` works from any folder.

## Rules

- No token appears in output, errors, the Console or an API answer (Constitution V).
- Reading settings stays in `internal/config`; the questions get their input, output and terminal from the caller, so tests need no real terminal and never touch the real home folder.

## Out of scope

A settings page in Studio, the macOS Keychain, starting at login, reading `.env` files, more than one profile, moving Books back.

## Acceptance

- A table test covers the order of flag, environment, file and default for every setting, and that Hosting ignores the file.
- First run with an empty home: three times Enter gives a running Studio with a `0600` file in a `0700` folder. The second start asks nothing.
- Without a terminal nothing waits: no file, broken file, and Books only in `./data` are each tested.
- Copying: a folder with Books arrives byte-identical and the source is unchanged. Full disk, interruption, a changed file, and a target with Books each leave both folders as they were.
- Token test: with a known token, force every failure in F and search the output for it. It is not found. A saved token is not sent to an address from the environment.
- `audiobook setup` while Studio saves a setting loses neither change.

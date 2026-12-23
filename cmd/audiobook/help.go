package main

const mainHelp = `audiobook turns ebooks into audiobooks (Studio) and serves them to phones (Hosting).

Commands:
  audiobook             start Studio (http://127.0.0.1:9393)
  audiobook setup       ask the settings questions again
  audiobook backup      write Books to one file
  audiobook restore     put the Books of a file back
  audiobook tts check   test the TTS Service
  audiobook storage     move Hosting's Library (storage migrate)

Main options:
  --mode studio|hosting   what to start (AUDIOBOOK_MODE; default studio)
  --addr HOST:PORT        listen address (AUDIOBOOK_ADDR)
  --data-dir DIR          folder for the data (AUDIOBOOK_DATA_DIR)
  -h, --help              this list; also for backup, restore and setup`

const setupHelp = `usage: audiobook setup [--data-dir DIR] [--addr HOST:PORT]

Asks the questions of the first start again, in a terminal, and saves the answers. It does not start Studio.`

const backupHelp = backupUsage + `

Writes all Books, or those named with --book, to a new zip file. Stop Studio first. Settings and tokens are
not in the file. The Chunk cache is left out unless --with-cache is given.`

const restoreHelp = restoreUsage + `

Puts the Books of a Backup back. Stop Studio first. It checks the whole file, lists what happens to each Book,
and asks before it replaces one that may have changed here. --dry-run only lists.`

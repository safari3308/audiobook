# Idea: the phone reads English Books itself

**State:** set aside on 2026-12-23. Wanted, but only when there is time. Nothing is built, tried or downloaded, and there is no spec yet. The next step is the trial below, not code in this repository.

## What it is

A Listener opens an English Book on Hosting that was published without audio. The phone turns the text into speech in the browser, with the open model Phonon 31M, and needs no TTS Service and no network once the model is stored.

It is an addition. The normal way to get audio stays the Studio, which can use a fast TTS Service: the audio is then an ordinary file, and lock screen, highlighting, seeking and Progress work as they do today.

## Decided

1. **Only for English Books, or Chapters, without audio.** Audio made by the Studio is always preferred.
2. **Listening with the screen locked is required.** The phone makes some minutes, or a whole Chapter, ahead and plays them like a file. If speech still stops when the screen is locked, the feature is not built.
3. **A trial on a real phone comes before the spec.** Go on only if the phone makes speech at least 3 times faster than it is played.
4. **Order:** after specs 029 and 030.

## Known facts (read on 2026-12-23, from the maker's documents)

- The npm package [`phonon-tts`](https://www.npmjs.com/package/phonon-tts) 0.10.1 (MIT or Apache 2.0, about 22 MB unpacked, no dependencies) runs the model in a Web Worker with WebAssembly. See its [browser guide](https://github.com/gradium-ai/xn-ptts/blob/main/ptts-wasm/js/README.md).
- The model [`gradium/phonon-31m-en`](https://huggingface.co/gradium/phonon-31m-en) is Apache 2.0, speaks English only, and its q8 file is about 65 MB. **The other Phonon models are CC BY-NC 4.0 and must not be used.**
- By default the package downloads the model from Hugging Face and keeps it in the browser's Cache API. It also accepts files from our own server.
- Safari and all browsers on iOS get a slower build, without Relaxed SIMD.
- Several threads need a cross-origin isolated page (`Cross-Origin-Opener-Policy: same-origin`, `Cross-Origin-Embedder-Policy: require-corp`). Then everything loaded from another origin must allow it, which includes audio from object Storage.
- WebGPU is optional; the maker says that on phones the threaded CPU build can be faster.
- The output is 24 kHz mono. As plain 16-bit WAV this is about 173 MB per hour, much more than the AAC files of the Studio.

## Not known

- Speed in a phone browser. The maker's figure for the iPhone 16 Pro (22 times real time) is for a native app on the Neural Engine, which a web app cannot use.
- Whether the browser keeps making speech with the screen locked or the app in the background, on iOS and on Android.
- Heat, battery and memory over an hour of listening.
- The author's phone model and system version; ask before the trial.

## The trial

A small page outside this repository, opened on the author's phone over HTTPS, so that threads and the cache work. It needs the author's OK for downloading the package.

1. Load time and memory, the first time and from the cache.
2. Speed on one Chapter: one thread, several threads, WebGPU.
3. Play a Chapter made ahead with the screen locked for 20 minutes, while the next one is being made.
4. Battery and heat after 30 minutes.
5. The author listens to one real Chapter: is the reading good enough across sentences?

## Questions for the spec, if the trial succeeds

- **Publishing without audio.** Publish now refuses included Chapters that are not narrated (specs 004 and 015). How does the author choose to publish text only, and how does the Library show it?
- **Our own rules.** The glossary says that Hosting never generates audio. The server still would not, but the wording and the constitution need a change, and probably an ADR.
- **Highlighting and Progress.** Speech can be made one Sentence at a time, which gives the times for highlighting. Progress has to point to a Sentence, because there is no Part to point into, and must survive a later Publish with audio.
- **Storage on the phone.** Keep the speech or make it again; compress it with WebCodecs where the browser can; show the size of model and speech in Downloads.
- **Voices.** One voice, or a choice by the Listener.
- **The model file.** Served by Hosting or by Hugging Face. The second one tells another company which address the Listener has.
- **Honesty.** Say in the app that the voice is synthetic.

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { fileUrl, type ChapterRef } from '../api/library';
import { audioSource } from '../lib/offline';
import { audioUnreachable, fetchedAudio, needsFetchedAudio, rememberFetchedAudio, type AudioFrom, type PlaybackFailure } from '../lib/audioFallback';
import { clampSpeed, locate, partOffsets } from '../lib/playback';

const SPEED_KEY = 'audiobook.speed';

/** How long the element may play a Storage's URL without reading anything of it before the player asks itself. */
const STALL_MS = 20_000;

export function loadSpeed(): number {
  const raw = Number(localStorage.getItem(SPEED_KEY));
  return raw ? clampSpeed(raw) : 1;
}

export interface PlayerState {
  playing: boolean;
  /** Seconds from the start of the Chapter. */
  time: number;
  speed: number;
  loading: boolean;
  /** '' when fine; 'play' when the audio could not be played. The page shows the translated text. */
  error: '' | 'play';
  /** The technical reason of the error. */
  failure: PlaybackFailure | null;
}

interface Options {
  bookId: string;
  chapter: ChapterRef | undefined;
  /** Start playing as soon as the Chapter is loaded. */
  autoplay: boolean;
  onChapterEnd: () => void;
  /** Where a Part's audio comes from; Hosting's published files by default, Studio's own for Preview. */
  audioUrl?: (partIndex: number) => string;
  /**
   * The element to play on, for a player that outlives this instance; a new one by default. iOS lets an
   * element start by itself only after the Listener has started it once.
   */
  element?: () => HTMLAudioElement;
  /** Where in the Chapter to load first, in seconds; its start by default. */
  startAt?: number;
}

/**
 * The one account of what the element holds and what the Listener wants. Every command and every event of the
 * element reads and writes it, so that they cannot disagree.
 */
interface Session {
  /** The Part, and the seconds into it where audio is or is to start. While not `placed`, `at` is the place. */
  part: number;
  at: number;
  /** The Listener wants sound. */
  want: boolean;
  /**
   * loading: the Part is on its way, and the element holds nothing of it. ready: it is on the element.
   * off: it failed, or was taken off; Play or a seek loads it again.
   */
  element: 'loading' | 'ready' | 'off';
  /** Where the source on the element came from. */
  from: AudioFrom;
  /** The element has read the source's metadata. */
  metadata: boolean;
  /**
   * The element has had data of the source and has been given the place. Until then its currentTime says
   * nothing and must not be set: iOS Safari, before an element's first play, never finishes such a seek.
   */
  placed: boolean;
  /** For a fetched source: the media error that led to it, and whether the missing type explains that error. */
  cause?: number;
  untyped: boolean;
}

/** One <audio> element that plays a Chapter's Parts back to back as if they were one track. */
export function usePlayer({ bookId, chapter, autoplay, onChapterEnd, audioUrl, element, startAt }: Options) {
  const [audio] = useState(() => element?.() ?? new Audio());
  const [state, setState] = useState<PlayerState>({
    playing: false, time: 0, speed: loadSpeed(), loading: true, error: '', failure: null,
  });
  const now = useRef<Session>({ part: 0, at: 0, want: autoplay, element: 'loading', from: 'network', metadata: false, placed: false, untyped: false });
  const [first] = useState(startAt);
  const revoke = useRef<() => void>(() => {});
  const endRef = useRef(onChapterEnd);
  const speedRef = useRef(state.speed);
  const [gen] = useState(() => ({ n: 0 })); // bumped to cancel loads that are still in flight
  const request = useRef<AbortController | null>(null);
  // The wait for an element that reads nothing, and the question asked when it was too long.
  const stall = useRef<ReturnType<typeof setTimeout>>(undefined);
  const probe = useRef<AbortController | null>(null);
  const onStall = useRef<() => void>(() => {});

  const offsets = useMemo(() => (chapter ? partOffsets(chapter.parts) : []), [chapter]);
  const duration = useMemo(() => chapter?.parts.reduce((sum, p) => sum + p.durationSeconds, 0) ?? 0, [chapter]);

  useEffect(() => {
    endRef.current = onChapterEnd;
  });

  /** Stops waiting for the element, and drops the question if it is under way. */
  const settle = useCallback(() => {
    clearTimeout(stall.current);
    stall.current = undefined;
    probe.current?.abort();
    probe.current = null;
  }, []);

  const fade = useRef<{ id: ReturnType<typeof setInterval>; from: number; done: (completed: boolean) => void } | null>(null);
  /** Stops a fade that is under way and puts the volume back. The fade's promise resolves false. */
  const cancelFade = useCallback(() => {
    const f = fade.current;
    if (!f) return;
    clearInterval(f.id);
    fade.current = null;
    audio.volume = f.from;
    f.done(false);
  }, [audio]);

  /**
   * Lowers the volume over `ms`, pauses, and puts the volume back. Resolves true when audio stopped and
   * false when the Listener cancelled it by playing, pausing or seeking. The fade follows the clock, so a
   * throttled timer in a background tab only makes it coarser. Browsers that fix the volume just pause late.
   */
  const fadeOutAndPause = useCallback(
    (ms: number) =>
      new Promise<boolean>((resolve) => {
        cancelFade();
        const from = audio.volume;
        const started = Date.now();
        const id = setInterval(() => {
          const elapsed = Date.now() - started;
          if (elapsed < ms) {
            audio.volume = Math.max(0, from * (1 - elapsed / ms));
            return;
          }
          clearInterval(id);
          fade.current = null;
          now.current.want = false;
          settle();
          audio.pause();
          audio.volume = from;
          audio.muted = false;
          setState((s) => ({ ...s, playing: false }));
          resolve(true);
        }, 250);
        fade.current = { id, from, done: resolve };
      }),
    [audio, cancelFade, settle]
  );

  /** Says that the Listener wants sound, or has stopped wanting it. */
  const show = useCallback((playing: boolean) => setState((s) => ({ ...s, playing })), []);

  const fail = useCallback((failure: PlaybackFailure) => {
    now.current.want = false;
    setState((s) => ({ ...s, loading: false, playing: false, error: 'play' as const, failure }));
  }, []);

  /**
   * Plays what is on the element, and sorts out a refusal. A browser that wants a tap first (NotAllowedError)
   * leaves the player paused and ready, and a start overtaken by a newer load or a pause (AbortError) is nothing
   * to report.
   *
   * A start at a chosen place that the element cannot be given yet is muted, so that the Part's own start
   * does not sound. The element may outlive this instance: whatever ends that wait also unmutes it.
   */
  const start = useCallback(async () => {
    const mine = gen.n;
    const { element, from } = now.current;
    if (element === 'ready' && from === 'network' && !stall.current && !probe.current) {
      stall.current = setTimeout(() => {
        stall.current = undefined;
        onStall.current();
      }, STALL_MS);
    }
    try {
      const started = audio.play();
      // Only after the call: a muted play() would get past the autoplay refusal, and unmuting would pause it.
      if (!now.current.placed && now.current.at > 0) audio.muted = true;
      await started;
    } catch (err) {
      const name = (err as { name?: string } | undefined)?.name;
      if (mine !== gen.n || name === 'AbortError') return;
      audio.muted = false;
      if (name === 'NotAllowedError') {
        settle();
        now.current.want = false;
        show(false);
      } else if (!(name === 'NotSupportedError' && audio.error)) {
        // A source that failed is answered for by the element's error event, which may still fetch it.
        fail({ from: now.current.from, name, message: (err as { message?: string } | undefined)?.message });
      }
    }
  }, [audio, fail, gen, settle, show]);

  /** Takes the source off the element and drops the events still queued for it. */
  const empty = useCallback(() => {
    settle();
    audio.removeAttribute('src');
    audio.load();
  }, [audio, settle]);

  /**
   * Call inside a tap whose audio only starts after a load. iOS then counts the element as started by the
   * Listener. An element that is playing already is, and is left alone.
   */
  const unlock = useCallback(() => {
    if (!audio.paused && !audio.error) return;
    if (now.current.element === 'ready') now.current.element = 'off';
    empty();
  }, [audio, empty]);

  /** Gives the element a source of the Part the session holds, and plays it if the Listener wants sound by then. */
  const adopt = useCallback(
    async (source: { src: string; revoke: () => void; from: AudioFrom; untyped?: boolean }, failed?: { code?: number; metadata: boolean }) => {
      const s = now.current;
      const previous = revoke.current;
      revoke.current = source.revoke;
      Object.assign(s, {
        element: 'ready',
        from: source.from,
        metadata: false,
        placed: false,
        cause: failed?.code,
        // Code 4 before any metadata is how a browser refuses a type it cannot tell.
        untyped: failed?.code === 4 && !failed.metadata && Boolean(source.untyped),
      });
      audio.src = source.src;
      previous(); // only now: the element held the old URL until here
      audio.playbackRate = speedRef.current;
      setState((v) => ({ ...v, loading: false, time: (offsets[s.part] ?? 0) + s.at }));
      if (s.want) await start();
      else show(false);
    },
    [audio, offsets, show, start]
  );

  /** Puts a Part on the element, then plays it if the Listener wants sound by then. `failed` asks for a second try. */
  const loadPart = useCallback(
    async (index: number, at: number, failed?: { code?: number; metadata: boolean }) => {
      if (!chapter) return;
      const s = now.current;
      const mine = ++gen.n;
      Object.assign(s, { part: index, at, element: 'loading', placed: false });
      request.current?.abort();
      settle();
      const controller = (request.current = new AbortController());
      // Nothing of the old source may sound while this one is fetched. Unlike emptying the element, pausing
      // keeps the permission iOS gave it.
      audio.pause();
      audio.muted = false;
      setState((v) => ({ ...v, loading: true, error: '', failure: null, time: (offsets[index] ?? 0) + at }));
      let attempt: AudioFrom = failed ? 'fallback' : 'network';
      try {
        const part = chapter.parts[index];
        const url = audioUrl ? audioUrl(part.index) : fileUrl(bookId, part.audio);
        let source: { src: string; revoke: () => void; from: AudioFrom; untyped?: boolean } = await audioSource(url);
        if (mine === gen.n && source.from === 'network' && (failed || needsFetchedAudio())) {
          attempt = 'fallback';
          source = await fetchedAudio(url, controller.signal);
        }
        if (mine !== gen.n) {
          source.revoke();
          return;
        }
        await adopt(source, failed);
      } catch (err) {
        if (mine === gen.n) {
          s.element = 'off';
          const { name, message, status } = (err ?? {}) as { name?: string; message?: string; status?: number };
          // Only Hosting's audio is in a Storage of its own; Studio's own comes from Studio.
          fail({ from: attempt, name, message, status, firstCode: failed?.code, unreachable: !audioUrl && audioUnreachable(err) });
        }
      }
    },
    [adopt, audio, audioUrl, bookId, chapter, fail, gen, offsets, settle]
  );

  // A Storage that drops what it is sent leaves the element without an answer and without an error. The player
  // then fetches the Part itself, as after an error, while the element goes on: whichever gets there first wins.
  useEffect(() => {
    onStall.current = () => {
      const s = now.current;
      // readyState 0: nothing of the source has been read, not even its metadata.
      if (!chapter || s.element !== 'ready' || s.from !== 'network' || !s.want || audio.paused || audio.readyState > 0 || navigator.onLine === false) return;
      const part = chapter.parts[s.part];
      const url = audioUrl ? audioUrl(part.index) : fileUrl(bookId, part.audio);
      const controller = (probe.current = new AbortController());
      fetchedAudio(url, controller.signal).then(
        (source) => {
          if (controller.signal.aborted) return source.revoke();
          probe.current = null;
          void adopt(source);
        },
        (err: unknown) => {
          if (controller.signal.aborted) return;
          probe.current = null;
          s.element = 'off';
          // Or the source could still start to sound under the message.
          audio.pause();
          empty();
          const { name, message, status } = (err ?? {}) as { name?: string; message?: string; status?: number };
          fail({ from: 'fallback', name, message, status, unreachable: !audioUrl && audioUnreachable(err) });
        }
      );
    };
  }, [adopt, audio, audioUrl, bookId, chapter, empty, fail]);

  // Wire the element's events once. An event counts only while this instance's source is on the element: at any
  // other time it belongs to a source that is being replaced, maybe one of an earlier Chapter.
  useEffect(() => {
    const s = now.current;
    const onTime = () => {
      if (s.element !== 'ready' || !s.placed) return;
      s.at = audio.currentTime;
      setState((v) => ({ ...v, time: (offsets[s.part] ?? 0) + s.at }));
    };
    const onPlay = () => {
      if (s.element === 'ready') show(true);
    };
    const onPause = () => {
      // Nobody waits for audio that is paused.
      if (s.element === 'ready' && audio.paused) settle();
      // A Part ending pauses the element for a moment; that is not the Listener pausing.
      if (s.element === 'ready' && !audio.ended) show(false);
    };
    const onEnded = () => {
      if (s.element !== 'ready') return;
      if (chapter && s.part + 1 < chapter.parts.length) {
        void loadPart(s.part + 1, 0);
      } else {
        // The Chapter is over: moving back into it must not start it again. A page that goes on to the next Chapter asks for it with `autoplay`.
        s.want = false;
        show(false);
        endRef.current();
      }
    };
    const onError = () => {
      if (s.element !== 'ready') return;
      audio.muted = false;
      settle();
      const code = audio.error?.code;
      // A browser may refuse the URL and still play the same bytes from a Blob. Code 1 is a load given up
      // on purpose, and offline there is nothing to fetch. The second try is never a network source, so it
      // cannot come back here.
      if (s.from === 'network' && code !== 1 && navigator.onLine !== false) {
        void loadPart(s.part, s.at, { code, metadata: s.metadata });
        return;
      }
      s.element = 'off';
      fail({ from: s.from, code, message: audio.error?.message, firstCode: s.cause });
    };
    const onMetadata = () => {
      if (s.element !== 'ready') return;
      settle(); // the element got there, also when the question is under way
      s.metadata = true;
      if (s.untyped) rememberFetchedAudio();
    };
    // Comes once per source, and before `playing`.
    const onData = () => {
      if (s.element !== 'ready') return;
      s.placed = true;
      if (Math.abs(audio.currentTime - s.at) > 0.1) {
        // The place may have been chosen after play() was called.
        if (!audio.paused) audio.muted = true;
        audio.currentTime = s.at;
      } else {
        audio.muted = false;
      }
    };
    const onSeeked = () => {
      if (s.element === 'ready' && s.placed) audio.muted = false;
    };
    // Sound is coming out, so whatever went wrong before is over.
    const onPlaying = () => {
      if (s.element === 'ready') setState((v) => (v.error ? { ...v, error: '', failure: null } : v));
    };
    audio.addEventListener('timeupdate', onTime);
    audio.addEventListener('play', onPlay);
    audio.addEventListener('pause', onPause);
    audio.addEventListener('ended', onEnded);
    audio.addEventListener('error', onError);
    audio.addEventListener('playing', onPlaying);
    audio.addEventListener('loadedmetadata', onMetadata);
    audio.addEventListener('loadeddata', onData);
    audio.addEventListener('seeked', onSeeked);
    return () => {
      audio.removeEventListener('timeupdate', onTime);
      audio.removeEventListener('play', onPlay);
      audio.removeEventListener('pause', onPause);
      audio.removeEventListener('ended', onEnded);
      audio.removeEventListener('error', onError);
      audio.removeEventListener('playing', onPlaying);
      audio.removeEventListener('loadedmetadata', onMetadata);
      audio.removeEventListener('loadeddata', onData);
      audio.removeEventListener('seeked', onSeeked);
    };
  }, [audio, chapter, fail, loadPart, offsets, settle, show]);

  // Load a Part whenever the Chapter changes; stop everything when the page goes away.
  useEffect(() => {
    const s = now.current;
    const from = chapter ? locate(chapter.parts, first ?? 0) : { part: 0, time: 0 };
    void loadPart(from.part, from.time);
    return () => {
      gen.n++;
      request.current?.abort();
      cancelFade();
      s.element = 'off';
      audio.pause();
      audio.muted = false;
      // So a shared element carries nothing into the next Chapter.
      empty();
      revoke.current();
      revoke.current = () => {};
    };
  }, [audio, cancelFade, chapter, empty, first, gen, loadPart]);

  /** Where audio is at this moment, in Chapter seconds; the state above can be an event behind. */
  const position = useCallback(() => {
    const s = now.current;
    const live = s.element === 'ready' && s.placed;
    return (offsets[s.part] ?? 0) + (live ? audio.currentTime : s.at);
  }, [audio, offsets]);

  const play = useCallback(() => {
    const s = now.current;
    cancelFade();
    s.want = true;
    // Over: the element holds the last Part, and Play means the Chapter from its start, not just that Part.
    const over = s.element === 'ready' && audio.ended && s.part > 0;
    if (s.element === 'ready' && !over) {
      void start();
      return;
    }
    unlock();
    show(true);
    if (over) void loadPart(0, 0);
    else if (s.element === 'off') void loadPart(s.part, s.at);
    // Otherwise the load under way starts it.
  }, [audio, cancelFade, loadPart, show, start, unlock]);
  const pause = useCallback(() => {
    cancelFade();
    now.current.want = false;
    settle();
    audio.pause();
    audio.muted = false;
    show(false);
  }, [audio, cancelFade, settle, show]);

  const seek = useCallback(
    (chapterTime: number, startPlaying = false) => {
      if (!chapter) return;
      const s = now.current;
      cancelFade();
      if (startPlaying) s.want = true;
      const total = chapter.parts.reduce((sum, p) => sum + p.durationSeconds, 0);
      const target = locate(chapter.parts, Math.min(Math.max(0, chapterTime), total));
      const here = target.part === s.part;
      if (here && s.element === 'ready') {
        s.at = target.time;
        if (s.placed) audio.currentTime = target.time; // otherwise onData gives it
        setState((v) => ({ ...v, time: (offsets[target.part] ?? 0) + target.time }));
        if (startPlaying) void start();
        return;
      }
      if (startPlaying) {
        unlock();
        show(true);
      }
      if (here && s.element === 'loading') {
        s.at = target.time;
        setState((v) => ({ ...v, time: (offsets[target.part] ?? 0) + target.time }));
      } else {
        void loadPart(target.part, target.time);
      }
    },
    [audio, cancelFade, chapter, loadPart, offsets, show, start, unlock]
  );

  const skip = useCallback((delta: number) => seek(position() + delta), [position, seek]);

  const setSpeed = useCallback(
    (value: number) => {
      const next = clampSpeed(value);
      speedRef.current = next;
      audio.playbackRate = next;
      localStorage.setItem(SPEED_KEY, String(next));
      setState((s) => ({ ...s, speed: next }));
    },
    [audio]
  );

  return { ...state, duration, play, pause, seek, skip, setSpeed, fadeOutAndPause, unlock, position };
}

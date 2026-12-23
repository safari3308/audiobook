import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { fileUrl, type ChapterRef } from '../api/library';
import { audioSource } from '../lib/offline';
import { fetchedAudio, needsFetchedAudio, rememberFetchedAudio, type AudioFrom, type PlaybackFailure } from '../lib/audioFallback';
import { clampSpeed, locate, partOffsets } from '../lib/playback';

const SPEED_KEY = 'audiobook.speed';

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
}

/** One <audio> element that plays a Chapter's Parts back to back as if they were one track. */
export function usePlayer({ bookId, chapter, autoplay, onChapterEnd, audioUrl, element }: Options) {
  const [audio] = useState(() => element?.() ?? new Audio());
  const [state, setState] = useState<PlayerState>({
    playing: false, time: 0, speed: loadSpeed(), loading: true, error: '', failure: null,
  });
  const part = useRef(0);
  const revoke = useRef<() => void>(() => {});
  const wantPlay = useRef(autoplay);
  const endRef = useRef(onChapterEnd);
  const speedRef = useRef(state.speed);
  const [gen] = useState(() => ({ n: 0 })); // bumped to cancel loads that are still in flight

  const offsets = useMemo(() => (chapter ? partOffsets(chapter.parts) : []), [chapter]);
  const duration = useMemo(() => chapter?.parts.reduce((sum, p) => sum + p.durationSeconds, 0) ?? 0, [chapter]);
  const transition = useRef(false);
  // True while this instance's own source is on the element. Events at any other time belong to a source
  // that is being replaced, maybe one of an earlier Chapter.
  const sourced = useRef(false);
  const from = useRef<AudioFrom>('network');
  /** Seconds into the current Part where audio is, or is to start. */
  const position = useRef(0);
  const request = useRef<AbortController | null>(null);
  /** Parts already fetched after their URL failed; each gets that once. */
  const fetched = useRef(new Set<number>());
  /** True when the current Part is not on the element in a playable way, so Play has to load it again. */
  const broken = useRef(false);

  useEffect(() => {
    endRef.current = onChapterEnd;
  });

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
          wantPlay.current = false;
          audio.pause();
          audio.volume = from;
          setState((s) => ({ ...s, playing: false }));
          resolve(true);
        }, 250);
        fade.current = { id, from, done: resolve };
      }),
    [audio, cancelFade]
  );

  const fail = useCallback((failure: PlaybackFailure) => {
    setState((s) => ({ ...s, loading: false, playing: false, error: 'play' as const, failure }));
  }, []);

  /**
   * Plays, and sorts out a refusal. A browser that wants a tap first (NotAllowedError) leaves the player
   * paused and ready, and a start overtaken by a newer load or a pause (AbortError) is nothing to report.
   */
  const start = useCallback(async () => {
    const mine = gen.n;
    try {
      await audio.play();
    } catch (err) {
      const name = (err as { name?: string } | undefined)?.name;
      if (mine !== gen.n || name === 'AbortError') return;
      if (name === 'NotAllowedError') {
        wantPlay.current = false;
        setState((s) => ({ ...s, playing: false }));
      } else if (!(name === 'NotSupportedError' && audio.error)) {
        // A source that failed is answered for by the element's error event, which may still fetch it.
        fail({ from: from.current, name, message: (err as { message?: string } | undefined)?.message });
      }
    }
  }, [audio, fail, gen]);

  /** Takes the source off the element and drops the events still queued for it. */
  const empty = useCallback(() => {
    sourced.current = false;
    audio.removeAttribute('src');
    audio.load();
  }, [audio]);

  /**
   * Call inside a tap whose audio only starts after a load. iOS then counts the element as started by the
   * Listener. An element that is playing already is, and is left alone.
   */
  const unlock = useCallback(() => {
    if (audio.paused || audio.error) empty();
  }, [audio, empty]);

  const loadPart = useCallback(
    async (index: number, startAt: number, play: boolean, refetch = false) => {
      if (!chapter) return;
      const mine = ++gen.n;
      part.current = index;
      position.current = startAt;
      request.current?.abort();
      const controller = (request.current = new AbortController());
      transition.current = true;
      sourced.current = false;
      broken.current = false;
      // The element that failed must not answer a tap while the Part is fetched.
      if (refetch) empty();
      revoke.current();
      revoke.current = () => {};
      setState((s) => ({ ...s, loading: true, error: '', failure: null }));
      let attempt: AudioFrom = refetch ? 'fallback' : 'network';
      try {
        const part = chapter.parts[index];
        const url = audioUrl ? audioUrl(part.index) : fileUrl(bookId, part.audio);
        let source: { src: string; revoke: () => void; from: AudioFrom } = await audioSource(url);
        if (mine === gen.n && source.from === 'network' && (refetch || needsFetchedAudio())) {
          attempt = 'fallback';
          source = await fetchedAudio(url, controller.signal);
        }
        if (mine !== gen.n) {
          source.revoke();
          return;
        }
        revoke.current = source.revoke;
        from.current = source.from;
        // A seek made while the Part was loading wins over where it was to start.
        const at = position.current;
        audio.src = source.src;
        sourced.current = true;
        audio.playbackRate = speedRef.current;
        audio.currentTime = at;
        if (at > 0) {
          // Some browsers ignore a seek made before the metadata is known; apply it again then.
          audio.addEventListener('loadedmetadata', () => { if (mine === gen.n) audio.currentTime = at; }, { once: true });
        }
        setState((s) => ({ ...s, loading: false, time: (offsets[index] ?? 0) + at }));
        transition.current = false;
        if (play && wantPlay.current) await start();
      } catch (err) {
        if (mine === gen.n) {
          transition.current = false;
          broken.current = true;
          const { name, message, status } = (err ?? {}) as { name?: string; message?: string; status?: number };
          fail({ from: attempt, name, message, status });
        }
      }
    },
    [audio, audioUrl, bookId, chapter, empty, fail, gen, offsets, start]
  );

  // Wire the element's events once.
  useEffect(() => {
    const onTime = () => {
      if (!sourced.current) return;
      position.current = audio.currentTime;
      setState((s) => ({ ...s, time: (offsets[part.current] ?? 0) + audio.currentTime }));
    };
    const onPlay = () => setState((s) => ({ ...s, playing: true }));
    const onPause = () => {
      // A Part ending, or a Part being swapped, pauses the element for a moment; that is not the listener pausing.
      if (!sourced.current || audio.ended || transition.current) return;
      setState((s) => ({ ...s, playing: false }));
    };
    const onEnded = () => {
      if (!sourced.current) return;
      if (chapter && part.current + 1 < chapter.parts.length) {
        transition.current = true;
        void loadPart(part.current + 1, 0, true);
      } else {
        // The Chapter is over: moving back into it must not start it again. A page that goes on to the next Chapter asks for it with `autoplay`.
        wantPlay.current = false;
        setState((s) => ({ ...s, playing: false }));
        endRef.current();
      }
    };
    const onError = () => {
      if (!sourced.current) return;
      const code = audio.error?.code;
      // A browser may refuse the URL and still play the same bytes from a Blob. Code 1 is a load given up
      // on purpose, and offline there is nothing to fetch.
      if (from.current === 'network' && code !== 1 && navigator.onLine !== false && !fetched.current.has(part.current)) {
        fetched.current.add(part.current);
        void loadPart(part.current, position.current, wantPlay.current, true);
        return;
      }
      broken.current = true;
      fail({ from: from.current, code, message: audio.error?.message });
    };
    const onMetadata = () => {
      if (sourced.current && from.current === 'fallback') rememberFetchedAudio();
    };
    // Sound is coming out, so whatever went wrong before is over.
    const onPlaying = () => setState((s) => (s.error ? { ...s, error: '', failure: null } : s));
    audio.addEventListener('timeupdate', onTime);
    audio.addEventListener('play', onPlay);
    audio.addEventListener('pause', onPause);
    audio.addEventListener('ended', onEnded);
    audio.addEventListener('error', onError);
    audio.addEventListener('playing', onPlaying);
    audio.addEventListener('loadedmetadata', onMetadata);
    return () => {
      audio.removeEventListener('timeupdate', onTime);
      audio.removeEventListener('play', onPlay);
      audio.removeEventListener('pause', onPause);
      audio.removeEventListener('ended', onEnded);
      audio.removeEventListener('error', onError);
      audio.removeEventListener('playing', onPlaying);
      audio.removeEventListener('loadedmetadata', onMetadata);
    };
  }, [audio, chapter, fail, loadPart, offsets]);

  // Load the first Part whenever the Chapter changes; stop everything when the page goes away.
  useEffect(() => {
    fetched.current.clear();
    void loadPart(0, 0, wantPlay.current);
    return () => {
      gen.n++;
      request.current?.abort();
      cancelFade();
      sourced.current = false;
      audio.pause();
      // So a shared element carries nothing into the next Chapter.
      empty();
      revoke.current();
      revoke.current = () => {};
    };
  }, [audio, cancelFade, empty, gen, loadPart]);

  const play = useCallback(() => {
    cancelFade();
    wantPlay.current = true;
    if (broken.current) {
      // A tap is a new try, with the second one allowed again.
      fetched.current.delete(part.current);
      unlock();
      void loadPart(part.current, position.current, true);
      return;
    }
    if (audio.ended && part.current > 0) {
      // The Chapter is over and the element holds its last Part: play it from the start, not just that Part.
      setState((s) => ({ ...s, playing: true }));
      void loadPart(0, 0, true);
      return;
    }
    void start();
  }, [audio, cancelFade, loadPart, start, unlock]);
  const pause = useCallback(() => {
    cancelFade();
    wantPlay.current = false;
    audio.pause();
    setState((s) => ({ ...s, playing: false }));
  }, [audio, cancelFade]);

  const seek = useCallback(
    (chapterTime: number, startPlaying = false) => {
      if (!chapter) return;
      cancelFade();
      if (startPlaying) wantPlay.current = true;
      const total = chapter.parts.reduce((sum, p) => sum + p.durationSeconds, 0);
      const target = locate(chapter.parts, Math.min(Math.max(0, chapterTime), total));
      if (target.part === part.current) {
        position.current = target.time;
        audio.currentTime = target.time;
        setState((s) => ({ ...s, time: (offsets[target.part] ?? 0) + target.time }));
        if (startPlaying) void start();
      } else {
        if (startPlaying) unlock();
        void loadPart(target.part, target.time, wantPlay.current);
      }
    },
    [audio, cancelFade, chapter, loadPart, offsets, start, unlock]
  );

  const skip = useCallback((delta: number) => seek((offsets[part.current] ?? 0) + audio.currentTime + delta), [audio, offsets, seek]);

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

  return { ...state, duration, play, pause, seek, skip, setSpeed, fadeOutAndPause, unlock };
}

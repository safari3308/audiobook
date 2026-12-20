import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { fileUrl, type ChapterRef } from '../api/library';
import { audioSource } from '../lib/offline';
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
}

interface Options {
  bookId: string;
  chapter: ChapterRef | undefined;
  /** Start playing as soon as the Chapter is loaded. */
  autoplay: boolean;
  onChapterEnd: () => void;
}

/** One <audio> element that plays a Chapter's Parts back to back as if they were one track. */
export function usePlayer({ bookId, chapter, autoplay, onChapterEnd }: Options) {
  const [audio] = useState(() => new Audio());
  const [state, setState] = useState<PlayerState>({
    playing: false, time: 0, speed: loadSpeed(), loading: true, error: '',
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

  useEffect(() => {
    endRef.current = onChapterEnd;
  });

  const loadPart = useCallback(
    async (index: number, startAt: number, play: boolean) => {
      if (!chapter) return;
      const mine = ++gen.n;
      part.current = index;
      transition.current = true;
      revoke.current();
      setState((s) => ({ ...s, loading: true, error: '' }));
      try {
        const source = await audioSource(fileUrl(bookId, chapter.parts[index].audio));
        if (mine !== gen.n) {
          source.revoke();
          return;
        }
        revoke.current = source.revoke;
        audio.src = source.src;
        audio.playbackRate = speedRef.current;
        audio.currentTime = startAt;
        if (startAt > 0) {
          // Some browsers ignore a seek made before the metadata is known; apply it again then.
          audio.addEventListener('loadedmetadata', () => { if (mine === gen.n) audio.currentTime = startAt; }, { once: true });
        }
        setState((s) => ({ ...s, loading: false, time: (offsets[index] ?? 0) + startAt }));
        transition.current = false;
        if (play && wantPlay.current) await audio.play();
      } catch {
        if (mine === gen.n) {
          transition.current = false;
          setState((s) => ({ ...s, loading: false, playing: false, error: 'play' as const }));
        }
      }
    },
    [audio, bookId, chapter, gen, offsets]
  );

  // Wire the element's events once.
  useEffect(() => {
    const onTime = () => setState((s) => ({ ...s, time: (offsets[part.current] ?? 0) + audio.currentTime }));
    const onPlay = () => setState((s) => ({ ...s, playing: true }));
    const onPause = () => {
      // A Part ending, or a Part being swapped, pauses the element for a moment; that is not the listener pausing.
      if (audio.ended || transition.current) return;
      setState((s) => ({ ...s, playing: false }));
    };
    const onEnded = () => {
      if (chapter && part.current + 1 < chapter.parts.length) {
        transition.current = true;
        void loadPart(part.current + 1, 0, true);
      } else {
        setState((s) => ({ ...s, playing: false }));
        endRef.current();
      }
    };
    const onError = () => setState((s) => ({ ...s, loading: false, playing: false, error: 'play' as const }));
    audio.addEventListener('timeupdate', onTime);
    audio.addEventListener('play', onPlay);
    audio.addEventListener('pause', onPause);
    audio.addEventListener('ended', onEnded);
    audio.addEventListener('error', onError);
    return () => {
      audio.removeEventListener('timeupdate', onTime);
      audio.removeEventListener('play', onPlay);
      audio.removeEventListener('pause', onPause);
      audio.removeEventListener('ended', onEnded);
      audio.removeEventListener('error', onError);
    };
  }, [audio, chapter, loadPart, offsets]);

  // Load the first Part whenever the Chapter changes; stop everything when the page goes away.
  useEffect(() => {
    void loadPart(0, 0, wantPlay.current);
    return () => {
      gen.n++;
      audio.pause();
      audio.removeAttribute('src');
      revoke.current();
      revoke.current = () => {};
    };
  }, [audio, gen, loadPart]);

  const play = useCallback(() => {
    wantPlay.current = true;
    void audio.play().catch(() =>
      setState((s) => ({ ...s, error: 'play' as const }))
    );
  }, [audio]);
  const pause = useCallback(() => {
    wantPlay.current = false;
    audio.pause();
    setState((s) => ({ ...s, playing: false }));
  }, [audio]);

  const seek = useCallback(
    (chapterTime: number, startPlaying = false) => {
      if (!chapter) return;
      if (startPlaying) wantPlay.current = true;
      const total = chapter.parts.reduce((sum, p) => sum + p.durationSeconds, 0);
      const target = locate(chapter.parts, Math.min(Math.max(0, chapterTime), total));
      if (target.part === part.current) {
        audio.currentTime = target.time;
        setState((s) => ({ ...s, time: (offsets[target.part] ?? 0) + target.time }));
        if (startPlaying) void audio.play().catch(() => setState((s) => ({ ...s, error: 'play' as const })));
      } else {
        void loadPart(target.part, target.time, wantPlay.current);
      }
    },
    [audio, chapter, loadPart, offsets]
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

  /** Lowers the volume over `ms`, pauses, and puts the volume back. Browsers that fix the volume just pause late. */
  const fadeOutAndPause = useCallback(
    (ms: number) =>
      new Promise<void>((resolve) => {
        const steps = 20;
        let n = 0;
        const from = audio.volume;
        const id = setInterval(() => {
          n++;
          audio.volume = Math.max(0, from * (1 - n / steps));
          if (n >= steps) {
            clearInterval(id);
            wantPlay.current = false;
            audio.pause();
            audio.volume = from;
            setState((s) => ({ ...s, playing: false }));
            resolve();
          }
        }, ms / steps);
      }),
    [audio]
  );

  return { ...state, duration, play, pause, seek, skip, setSpeed, fadeOutAndPause };
}

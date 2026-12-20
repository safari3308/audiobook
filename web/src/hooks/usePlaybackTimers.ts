import { useCallback, useEffect, useRef, useState } from 'react';
import { dueStop, loadCapMinutes, secondsLeft, type SleepTimer, type StopReason } from '../lib/timers';

interface Options {
  playing: boolean;
  /** Fades out and pauses audio; resolves when audio has stopped. */
  stop: (reason: StopReason) => Promise<void> | void;
  /** For tests. */
  now?: () => number;
}

const INTERACTIONS = ['pointerdown', 'keydown', 'touchstart', 'scroll'] as const;

/** Sleep Timer and Unattended Cap. Both only run while audio plays. */
export function usePlaybackTimers({ playing, stop, now = Date.now }: Options) {
  const [sleep, setSleep] = useState<SleepTimer>(null);
  const [left, setLeft] = useState(0);
  const [stoppedBy, setStoppedBy] = useState<StopReason | null>(null);
  const last = useRef(now());
  const stopRef = useRef(stop);
  const nowRef = useRef(now);
  const stopping = useRef(false);
  useEffect(() => {
    stopRef.current = stop;
    nowRef.current = now;
  });

  const touch = useCallback(() => {
    last.current = nowRef.current();
  }, []);

  // Any touch, key or scroll counts as the Listener being there.
  useEffect(() => {
    for (const type of INTERACTIONS) document.addEventListener(type, touch, { passive: true, capture: true });
    return () => {
      for (const type of INTERACTIONS) document.removeEventListener(type, touch, { capture: true });
    };
  }, [touch]);

  // Pressing play starts a new unattended stretch.
  useEffect(() => {
    if (playing) {
      last.current = nowRef.current();
      setStoppedBy(null);
    }
  }, [playing]);

  useEffect(() => {
    if (!playing) return;
    const id = setInterval(() => {
      const t = nowRef.current();
      setLeft(secondsLeft(sleep, t));
      if (stopping.current) return;
      const reason = dueStop(t, sleep, last.current, loadCapMinutes());
      if (!reason) return;
      stopping.current = true;
      void Promise.resolve(stopRef.current(reason)).finally(() => {
        stopping.current = false;
        setStoppedBy(reason);
        if (reason === 'sleep') setSleep(null);
      });
    }, 1000);
    return () => clearInterval(id);
  }, [playing, sleep]);

  const startSleep = useCallback((choice: number | 'chapter' | null) => {
    setStoppedBy(null);
    if (choice === null) {
      setSleep(null);
      setLeft(0);
    } else if (choice === 'chapter') {
      setSleep({ kind: 'chapter' });
    } else {
      const deadline = nowRef.current() + choice * 60_000;
      setSleep({ kind: 'minutes', deadline });
      setLeft(Math.ceil((deadline - nowRef.current()) / 1000));
    }
  }, []);

  /** Called when the last Part of a Chapter ends. True means a Sleep Timer for the Chapter end is set and fired. */
  const chapterEnded = useCallback((): boolean => {
    if (sleep?.kind !== 'chapter') return false;
    setSleep(null);
    setStoppedBy('chapter');
    return true;
  }, [sleep]);

  return { sleep, secondsLeft: left, stoppedBy, startSleep, chapterEnded, touch };
}

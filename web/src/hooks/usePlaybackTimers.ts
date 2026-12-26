import { useCallback, useEffect, useRef, useSyncExternalStore } from 'react';
import { dueStop, loadCapMinutes, secondsLeft, type SleepTimer, type StopReason } from '../lib/timers';

interface Options {
  playing: boolean;
  /** Fades out and pauses audio. Resolves true when audio stopped, false when the Listener cancelled it. */
  stop: (reason: StopReason) => Promise<boolean | void> | boolean | void;
  /** For tests. */
  now?: () => number;
}

// Interactions that mean the Listener is there. Scrolling is left out on purpose: the reader scrolls by
// itself to follow the audio.
const INTERACTIONS = ['pointerdown', 'keydown', 'touchstart', 'wheel'] as const;

// The timers outlive the player: each Chapter has its own player, but a Sleep Timer or the Unattended Cap
// must keep counting across them.
interface Shared {
  sleep: SleepTimer;
  secondsLeft: number;
  stoppedBy: StopReason | null;
  /** When playback paused with a timer running; the deadline moves by the pause. */
  pausedAt: number | null;
}
let shared: Shared = { sleep: null, secondsLeft: 0, stoppedBy: null, pausedAt: null };
let lastInteraction = Date.now();
let stopping = false;
const listeners = new Set<() => void>();

function update(patch: Partial<Shared>) {
  shared = { ...shared, ...patch };
  listeners.forEach((l) => l());
}
const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => void listeners.delete(l);
};

/** Forgets everything: the Listener closed the session or signed out; also for tests. */
export function resetPlaybackTimers() {
  shared = { sleep: null, secondsLeft: 0, stoppedBy: null, pausedAt: null };
  lastInteraction = Date.now();
  stopping = false;
  listeners.forEach((l) => l());
}

/** Drops the note of why audio paused; a running Sleep Timer stays. */
export function clearStopReason() {
  if (shared.stoppedBy) update({ stoppedBy: null });
}

/** Sleep Timer and Unattended Cap. Both only run while audio plays. */
export function usePlaybackTimers({ playing, stop, now = Date.now }: Options) {
  const state = useSyncExternalStore(subscribe, () => shared);
  const stopRef = useRef(stop);
  const nowRef = useRef(now);
  useEffect(() => {
    stopRef.current = stop;
    nowRef.current = now;
  });

  const touch = useCallback(() => {
    lastInteraction = nowRef.current();
  }, []);

  useEffect(() => {
    for (const type of INTERACTIONS) document.addEventListener(type, touch, { passive: true, capture: true });
    return () => {
      for (const type of INTERACTIONS) document.removeEventListener(type, touch, { capture: true });
    };
  }, [touch]);

  // Pausing freezes a Sleep Timer; playing again lets the rest of it run. Pressing play also starts a new
  // unattended stretch.
  useEffect(() => {
    const t = nowRef.current();
    if (!playing) {
      if (shared.sleep?.kind === 'minutes' && shared.pausedAt === null) update({ pausedAt: t });
      return;
    }
    lastInteraction = t;
    const patch: Partial<Shared> = { stoppedBy: null };
    if (shared.pausedAt !== null && shared.sleep?.kind === 'minutes') {
      patch.sleep = { kind: 'minutes', deadline: shared.sleep.deadline + (t - shared.pausedAt) };
    }
    update({ ...patch, pausedAt: null });
  }, [playing]);

  useEffect(() => {
    if (!playing) return;
    const id = setInterval(() => {
      const t = nowRef.current();
      update({ secondsLeft: secondsLeft(shared.sleep, t) });
      if (stopping) return;
      const reason = dueStop(t, shared.sleep, lastInteraction, loadCapMinutes());
      if (!reason) return;
      stopping = true;
      void Promise.resolve(stopRef.current(reason))
        .then((completed) => {
          if (completed === false) {
            // The Listener took over during the fade: an expired Sleep Timer is dropped, the Cap starts again.
            lastInteraction = nowRef.current();
            if (reason === 'sleep') update({ sleep: null, secondsLeft: 0 });
            return;
          }
          update(reason === 'sleep' ? { stoppedBy: reason, sleep: null, secondsLeft: 0 } : { stoppedBy: reason });
        })
        .finally(() => {
          stopping = false;
        });
    }, 1000);
    return () => clearInterval(id);
  }, [playing]);

  const startSleep = useCallback((choice: number | 'chapter' | null) => {
    if (choice === null) {
      update({ sleep: null, secondsLeft: 0, stoppedBy: null, pausedAt: null });
    } else if (choice === 'chapter') {
      update({ sleep: { kind: 'chapter' }, stoppedBy: null, pausedAt: null });
    } else {
      const deadline = nowRef.current() + choice * 60_000;
      update({ sleep: { kind: 'minutes', deadline }, secondsLeft: choice * 60, stoppedBy: null, pausedAt: playing ? null : nowRef.current() });
    }
  }, [playing]);

  /** Called when the last Part of a Chapter ends. True means a Sleep Timer for the Chapter end was set: stay here. */
  const chapterEnded = useCallback((): boolean => {
    if (shared.sleep?.kind !== 'chapter') return false;
    update({ sleep: null, stoppedBy: 'chapter' });
    return true;
  }, []);

  /** True while a timer is fading audio out; the Chapter must not move on then. */
  const isStopping = useCallback(() => stopping, []);

  return { sleep: state.sleep, secondsLeft: state.secondsLeft, stoppedBy: state.stoppedBy, startSleep, chapterEnded, isStopping, touch };
}

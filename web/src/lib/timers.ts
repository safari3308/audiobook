const CAP_KEY = 'audiobook.cap';

/** Minutes of Sleep Timer on offer; 'chapter' stops at the end of the Chapter. */
export const SLEEP_MINUTES = [5, 10, 15, 30, 45, 60] as const;
/** Minutes of silence from the Listener before audio pauses by itself. */
export const CAP_MINUTES = [30, 60, 90, 120] as const;
export const DEFAULT_CAP_MINUTES = 60;
/** The fade before a timer stops audio. */
export const FADE_MS = 8000;

export type SleepTimer = { kind: 'minutes'; deadline: number } | { kind: 'chapter' } | null;
export type StopReason = 'sleep' | 'chapter' | 'cap';

export function loadCapMinutes(): number {
  const n = Number(localStorage.getItem(CAP_KEY));
  return (CAP_MINUTES as readonly number[]).includes(n) ? n : DEFAULT_CAP_MINUTES;
}

export function saveCapMinutes(minutes: number) {
  if ((CAP_MINUTES as readonly number[]).includes(minutes)) localStorage.setItem(CAP_KEY, String(minutes));
}

/**
 * What to do at this moment while audio plays: a Sleep Timer past its deadline stops it, and so does
 * the Unattended Cap when the Listener has not touched the app for that long. The Sleep Timer wins when
 * both are due, because it is the Listener's explicit request.
 */
export function dueStop(now: number, sleep: SleepTimer, lastInteraction: number, capMinutes: number): StopReason | null {
  if (sleep?.kind === 'minutes' && now >= sleep.deadline) return 'sleep';
  if (now - lastInteraction >= capMinutes * 60_000) return 'cap';
  return null;
}

/** Whole seconds left on a Sleep Timer, never negative. */
export function secondsLeft(sleep: SleepTimer, now: number): number {
  return sleep?.kind === 'minutes' ? Math.max(0, Math.ceil((sleep.deadline - now) / 1000)) : 0;
}

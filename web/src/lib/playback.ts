import type { PartRef, TimedSentence } from '../api/library';

export const MIN_SPEED = 0.75;
export const MAX_SPEED = 2.5;
export const SPEED_STEP = 0.05;

/** Rounds a speed to the 0.05 grid and keeps it between 0.75 and 2.5. */
export function clampSpeed(value: number): number {
  if (!Number.isFinite(value)) return 1;
  const stepped = Math.round(value / SPEED_STEP) * SPEED_STEP;
  return Math.round(Math.min(MAX_SPEED, Math.max(MIN_SPEED, stepped)) * 100) / 100;
}

/** Formats seconds as m:ss or h:mm:ss. */
export function formatClock(totalSeconds: number): string {
  const s = Math.max(0, Math.floor(Number.isFinite(totalSeconds) ? totalSeconds : 0));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = String(s % 60).padStart(2, '0');
  return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${sec}` : `${m}:${sec}`;
}

/** Start time of each Part within its Chapter, from the Part durations. */
export function partOffsets(parts: Pick<PartRef, 'durationSeconds'>[]): number[] {
  const out: number[] = [];
  let sum = 0;
  for (const p of parts) {
    out.push(sum);
    sum += p.durationSeconds;
  }
  return out;
}

/** Which Part holds a Chapter time, and the time inside that Part. */
export function locate(parts: Pick<PartRef, 'durationSeconds'>[], chapterTime: number): { part: number; time: number } {
  const offsets = partOffsets(parts);
  const t = Math.max(0, chapterTime);
  for (let i = parts.length - 1; i >= 0; i--) {
    if (t >= offsets[i]) return { part: i, time: Math.min(t - offsets[i], parts[i].durationSeconds) };
  }
  return { part: 0, time: 0 };
}

/** Index of the Sentence playing at time t (the last one that started), or -1 before the first. */
export function activeSentence(sentences: Pick<TimedSentence, 'start'>[], t: number): number {
  let lo = 0;
  let hi = sentences.length - 1;
  let found = -1;
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    if (sentences[mid].start <= t) {
      found = mid;
      lo = mid + 1;
    } else {
      hi = mid - 1;
    }
  }
  return found;
}

/** Chapter-wide Sentence times: each Part's timings shifted by the Part's start. */
export function chapterSentences(
  parts: Pick<PartRef, 'durationSeconds'>[],
  timings: { sentences: TimedSentence[] }[]
): TimedSentence[] {
  const offsets = partOffsets(parts);
  return timings.flatMap((t, i) =>
    t.sentences.map((s) => ({ id: s.id, start: s.start + (offsets[i] ?? 0), end: s.end + (offsets[i] ?? 0) }))
  );
}

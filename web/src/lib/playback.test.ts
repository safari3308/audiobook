import { describe, expect, it } from 'vitest';
import { activeSentence, chapterSentences, clampSpeed, formatClock, locate, partOffsets } from './playback';

describe('clampSpeed', () => {
  it('keeps 0.75 to 2.5 in steps of 0.05', () => {
    expect(clampSpeed(0.1)).toBe(0.75);
    expect(clampSpeed(9)).toBe(2.5);
    expect(clampSpeed(1.03)).toBe(1.05);
    expect(clampSpeed(1.22)).toBe(1.2);
    expect(clampSpeed(2.5)).toBe(2.5);
    expect(clampSpeed(NaN)).toBe(1);
  });
});

describe('formatClock', () => {
  it('formats m:ss and h:mm:ss', () => {
    expect(formatClock(65.9)).toBe('1:05');
    expect(formatClock(3725)).toBe('1:02:05');
    expect(formatClock(-4)).toBe('0:00');
    expect(formatClock(NaN)).toBe('0:00');
  });
});

describe('parts and sentences', () => {
  const parts = [{ durationSeconds: 300 }, { durationSeconds: 200 }, { durationSeconds: 100 }];

  it('offsets and locate', () => {
    expect(partOffsets(parts)).toEqual([0, 300, 500]);
    expect(locate(parts, 0)).toEqual({ part: 0, time: 0 });
    expect(locate(parts, 299.5)).toEqual({ part: 0, time: 299.5 });
    expect(locate(parts, 300)).toEqual({ part: 1, time: 0 });
    expect(locate(parts, 550)).toEqual({ part: 2, time: 50 });
    expect(locate(parts, 9999)).toEqual({ part: 2, time: 100 });
    expect(locate(parts, -5)).toEqual({ part: 0, time: 0 });
    expect(locate([], 5)).toEqual({ part: 0, time: 0 });
  });

  it('finds the active sentence', () => {
    const s = [{ start: 0 }, { start: 2 }, { start: 5 }];
    expect(activeSentence(s, -1)).toBe(-1);
    expect(activeSentence(s, 0)).toBe(0);
    expect(activeSentence(s, 1.9)).toBe(0);
    expect(activeSentence(s, 2)).toBe(1);
    expect(activeSentence(s, 100)).toBe(2);
    expect(activeSentence([], 1)).toBe(-1);
  });

  it('shifts part timings into chapter time', () => {
    const out = chapterSentences(parts.slice(0, 2), [
      { sentences: [{ id: 'a', start: 0, end: 4 }] },
      { sentences: [{ id: 'b', start: 1, end: 3 }] },
    ]);
    expect(out).toEqual([
      { id: 'a', start: 0, end: 4 },
      { id: 'b', start: 301, end: 303 },
    ]);
    expect(chapterSentences([], [{ sentences: [{ id: 'x', start: 1, end: 2 }] }])[0].start).toBe(1);
  });
});

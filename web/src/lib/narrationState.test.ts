import { describe, expect, it } from 'vitest';
import type { ChapterNarration } from '../api/narration';
import { hasAudio } from './narrationState';

describe('hasAudio', () => {
  it('is true whenever there are audio files, whatever the state', () => {
    const of = (state: ChapterNarration['state'], parts: number) => hasAudio({ id: 'a', state, parts, durationSeconds: 1 });
    expect([of('ready', 1), of('stale', 2), of('running', 1)]).toEqual([true, true, true]);
    expect([of('none', 0), of('failed', 0), hasAudio(undefined)]).toEqual([false, false, false]);
  });
});

import { describe, expect, it } from 'vitest';
import type { ChapterNarration } from '../api/narration';
import { outdatedIds } from './narrationState';

describe('outdatedIds', () => {
  it('lists included Chapters with outdated audio, in book order', () => {
    const chapters = [
      { id: 'a', excluded: false },
      { id: 'b', excluded: true },
      { id: 'c', excluded: false },
      { id: 'd', excluded: false },
    ];
    const states: ChapterNarration[] = ['c', 'b', 'a'].map((id) => ({ id, state: 'stale', parts: 1, durationSeconds: 1 }));
    states.push({ id: 'd', state: 'ready', parts: 1, durationSeconds: 1 });
    expect(outdatedIds(chapters, states)).toEqual(['a', 'c']);
    expect(outdatedIds(chapters, undefined)).toEqual([]);
  });
});

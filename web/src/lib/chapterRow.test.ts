import { describe, expect, it } from 'vitest';
import type { ChapterNarration, NarrationJob } from '../api/narration';
import type { Gaps } from './chapterGaps';
import { chapterRow } from './chapterRow';

const status = (state: ChapterNarration['state'], over = {}): ChapterNarration => ({ id: 'a', state, parts: 1, durationSeconds: 65, ...over });
const row = (s?: ChapterNarration, over = {}) => chapterRow({ id: 'a', choice: 'narrate', status: s, ...over });
const job = { bookId: 'b', state: 'running', chapterId: 'a', chunksDone: 0, chunksTotal: 9, chapterChunksDone: 1, chapterChunksTotal: 4 } as NarrationJob;

describe('chapterRow', () => {
  it('has a dot and a short text for every state', () => {
    expect(row()).toEqual({ dot: 'none', text: null });
    expect(row(status('ready'))).toEqual({ dot: 'ready', text: { kind: 'duration', seconds: 65 } });
    expect(row(status('stale'))).toEqual({ dot: 'outdated', text: { kind: 'outdated' } });
    expect(row(status('failed', { error: 'x' }))).toEqual({ dot: 'failed', text: { kind: 'failed', error: 'x' } });
    expect(row(status('running'))).toEqual({ dot: 'running', text: { kind: 'percent', value: 0 } });
  });

  it('shows the progress of the running chapter, also before its status says so', () => {
    expect(row(undefined, { job })).toEqual({ dot: 'running', text: { kind: 'percent', value: 25 } });
  });

  it('shows the choice of a Chapter that is not narrated over everything but a running job', () => {
    expect(row(status('ready'), { choice: 'leaveOut' })).toEqual({ dot: 'none', text: { kind: 'leave-out' } });
    expect(row(status('ready'), { choice: 'text' })).toEqual({ dot: 'none', text: { kind: 'text-only' } });
    expect(row(status('running'), { choice: 'text', job }).dot).toBe('running');
  });

  it('says what is missing or repeated in place of the state', () => {
    const gaps = (jump: unknown) => ({ gaps: { count: 1, before: new Map([['a', jump]]), after: new Map() } as unknown as Gaps });
    expect(row(status('ready'), gaps({ from: 2, to: 3 }))).toEqual({ dot: 'ready', text: { kind: 'missing', from: 2, to: 3 } });
    expect(row(undefined, gaps({ repeat: 4 })).text).toEqual({ kind: 'repeats', number: 4 });
  });
});

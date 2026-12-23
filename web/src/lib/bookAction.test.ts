import { describe, expect, it } from 'vitest';
import type { ChapterNarration, NarrationJob } from '../api/narration';
import { bookStatus } from './bookAction';

const chapters = [{ id: 'a', excluded: false }, { id: 'b', excluded: false }, { id: 'x', excluded: true }];
const state = (id: string, s: ChapterNarration['state']): ChapterNarration => ({ id, state: s, parts: 1, durationSeconds: 1 });
const job = (over: Partial<NarrationJob>): NarrationJob => ({ bookId: 'b1', state: 'cancelled', chunksDone: 0, chunksTotal: 1, plan: ['a', 'b'], finished: [], ...over });
const of = (states: ChapterNarration[], j: NarrationJob | null = null, voice = 'v') => bookStatus({ chapters, narration: { job: j, chapters: states }, voice });

describe('bookStatus', () => {
  it('counts included chapters only', () => {
    expect(of([state('a', 'ready'), state('b', 'stale'), state('x', 'stale')])).toMatchObject({ included: 2, narrated: 1, pending: ['b'], outdated: ['b'] });
  });

  it('picks the primary button in order: pause, voice, resume, narrate, publish', () => {
    expect(of([], job({ state: 'running' }), '').action).toBe('pause');
    expect(of([], job({}), '').action).toBe('choose-voice');
    expect(of([], job({})).action).toBe('resume');
    expect(of([state('a', 'ready')]).action).toBe('narrate');
    expect(of([state('a', 'ready'), state('b', 'ready')]).action).toBe('publish');
    expect(bookStatus({ chapters, narration: null, voice: 'v' }).action).toBe('narrate');
  });

  it('resumes only what is still included, and says when other chapters need audio too', () => {
    expect(of([], job({ plan: ['a', 'x'] }))).toMatchObject({ remaining: ['a'], narrateToo: true });
    expect(of([], job({})).narrateToo).toBe(false);
    expect(of([state('b', 'ready')], job({ plan: ['x'] })).action).toBe('narrate');
  });
});

describe('a voice that is not available', () => {
  const chapters = [{ id: 'a', excluded: false }];
  const narration = (state: 'ready' | 'stale') => ({ job: null, chapters: [{ id: 'a', state, parts: 1, durationSeconds: 1 }] });
  it('asks for another only when something is left to narrate', () => {
    expect(bookStatus({ chapters, narration: narration('stale'), voice: 'v', voiceUnavailable: true }).action).toBe('choose-voice');
    expect(bookStatus({ chapters, narration: narration('ready'), voice: 'v', voiceUnavailable: true }).action).toBe('publish');
  });
});

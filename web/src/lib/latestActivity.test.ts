import { describe, expect, it } from 'vitest';
import type { ConsoleEntry } from '../api/console';
import type { NarrationJob } from '../api/narration';
import { latestActivity } from './latestActivity';

const event = (kind: string, over = {}) => ({ seq: 1, at: 't', kind, bookId: 'b', chapterTitle: 'C', ...over }) as ConsoleEntry;
const job = { bookId: 'b', state: 'done', chunksDone: 1, chunksTotal: 1 } as NarrationJob;

describe('latestActivity', () => {
  it('takes the newest event', () => {
    expect(latestActivity([event('chapter-done'), event('chunk-done', { chunk: 2, chunks: 5 })], job)).toEqual({ at: 't', activity: { kind: 'passage', title: 'C', done: 2, total: 5 } });
    expect(latestActivity([event('chapter-failed', { error: 'x' })], null)?.activity).toEqual({ kind: 'chapter-failed', title: 'C', error: 'x' });
    expect(latestActivity([event('job-started')], null)?.activity).toEqual({ kind: 'job', state: 'running' });
    expect(latestActivity([event('job-ended')], job)?.activity).toEqual({ kind: 'job', state: 'done' });
    expect(latestActivity([event('job-ended')], null)).toBeNull();
    expect(latestActivity([event('job-ended', { state: 'cancelled' })], null)?.activity).toEqual({ kind: 'job', state: 'cancelled' });
  });

  it('looks past entries of other sources', () => {
    expect(latestActivity([event('chapter-done'), event('publish-failed'), event('tts-retry')], null)?.activity.kind).toBe('chapter-done');
  });

  it('says that audio was cleared, and falls back to the job', () => {
    expect(latestActivity([event('chapter-done'), event('audio-cleared')], job)).toEqual({ at: 't', activity: { kind: 'cleared' } });
    expect(latestActivity([], job)).toEqual({ activity: { kind: 'job', state: 'done' } });
    expect(latestActivity([], null)).toBeNull();
  });
});

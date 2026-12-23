import type { ConsoleEntry } from '../api/console';
import type { NarrationJob } from '../api/narration';

/** The one line the collapsed bottom panel shows about narration. */
export type Activity =
  | { kind: 'passage'; title: string; done: number; total: number }
  | { kind: 'chapter-done'; title: string }
  | { kind: 'chapter-failed'; title: string; error: string }
  | { kind: 'cleared' }
  | { kind: 'job'; state: NarrationJob['state'] };

/** The newest news about a Book's narration: from the Console, else from the job snapshot (after a reload). */
export function latestActivity(events: ConsoleEntry[], job: NarrationJob | null): { at?: string; activity: Activity } | null {
  for (let i = events.length - 1; i >= 0; i--) {
    const e = events[i];
    const title = e.chapterTitle ?? '';
    switch (e.kind) {
      case 'chunk-started':
      case 'chunk-done':
        return { at: e.at, activity: { kind: 'passage', title, done: e.chunk ?? 0, total: e.chunks ?? 0 } };
      case 'chapter-done':
        return { at: e.at, activity: { kind: 'chapter-done', title } };
      case 'chapter-failed':
        return { at: e.at, activity: { kind: 'chapter-failed', title, error: e.error ?? '' } };
      case 'job-started':
        return { at: e.at, activity: { kind: 'job', state: 'running' } };
      case 'job-ended': {
        const state = e.job?.state ?? (e.state as NarrationJob['state'] | undefined) ?? job?.state;
        return state ? { at: e.at, activity: { kind: 'job', state } } : null;
      }
      case 'audio-cleared':
        return { at: e.at, activity: { kind: 'cleared' } }; // what came before may be about audio that is gone
    }
  }
  return job ? { activity: { kind: 'job', state: job.state } } : null;
}

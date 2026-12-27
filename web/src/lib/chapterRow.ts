import type { ChapterNarration, NarrationJob } from '../api/narration';
import type { ChapterChoice } from './chapterChoice';
import type { Gaps } from './chapterGaps';

export type Dot = 'none' | 'ready' | 'running' | 'failed' | 'outdated';

/** The short text on the right of a Chapter row. */
export type RowText =
  | { kind: 'duration'; seconds: number }
  | { kind: 'percent'; value: number }
  | { kind: 'failed'; error?: string }
  | { kind: 'outdated' }
  | { kind: 'text-only' }
  | { kind: 'leave-out' }
  | { kind: 'missing'; from: number; to: number }
  | { kind: 'repeats'; number: number };

export interface RowState {
  dot: Dot;
  /** Null when there is nothing worth saying (a Chapter that is not narrated). */
  text: RowText | null;
}

interface Input {
  id: string;
  choice: ChapterChoice;
  status: ChapterNarration | undefined;
  job?: NarrationJob | null;
  /** Given only while the Number gaps filter is on: a jump before this Chapter replaces its state text. */
  gaps?: Gaps;
}

/** What one row of the Chapter list shows: its state dot and the text on the right. */
export function chapterRow({ id, choice, status, job, gaps }: Input): RowState {
  const dot = dotOf(id, status, job);
  const jump = gaps?.before.get(id);
  if (jump) return { dot, text: 'repeat' in jump ? { kind: 'repeats', number: jump.repeat } : { kind: 'missing', ...jump } };
  if (dot === 'running') {
    const total = job?.chapterId === id ? (job.chapterChunksTotal ?? 0) : 0;
    return { dot, text: { kind: 'percent', value: total > 0 ? Math.round(((job?.chapterChunksDone ?? 0) / total) * 100) : 0 } };
  }
  if (choice !== 'narrate') return { dot: 'none', text: { kind: choice === 'text' ? 'text-only' : 'leave-out' } };
  if (dot === 'failed') return { dot, text: { kind: 'failed', error: status?.error } };
  if (dot === 'outdated') return { dot, text: { kind: 'outdated' } };
  if (dot === 'ready') return { dot, text: { kind: 'duration', seconds: status?.durationSeconds ?? 0 } };
  return { dot, text: null };
}

function dotOf(id: string, status: ChapterNarration | undefined, job: NarrationJob | null | undefined): Dot {
  if (status?.state === 'running' || (job?.state === 'running' && job.chapterId === id)) return 'running';
  if (status?.state === 'stale') return 'outdated';
  return status?.state ?? 'none';
}

import type { ChapterStat } from '../api/books';
import type { ChapterNarration } from '../api/narration';
import type { Gaps } from './chapterGaps';

export type ProblemKind = 'failed' | 'stale' | 'gap';

/** One thing that needs the author's attention in a Chapter. Pure data: the list renders it, the badge counts it. */
export interface Problem {
  /** `<kind>:<chapterId>`; unique, so it is safe as a React key (titles can repeat). */
  id: string;
  kind: ProblemKind;
  chapterId: string;
  chapterTitle: string;
  /** The server's error text for a failed narration. */
  error?: string;
  /** Chapter numbers missing before this Chapter. */
  missing?: { from: number; to: number };
  /** The number this Chapter repeats or goes back to. */
  repeat?: number;
}

interface Input {
  chapters: ChapterStat[];
  /** Narration state per Chapter; null while it is not loaded. */
  narration: ChapterNarration[] | null;
  gaps: Gaps | null;
}

/**
 * Problems in Chapter order: failed and outdated audio (included Chapters only: an excluded Chapter is never
 * narrated or published) and Chapter-number gaps, which the Chapter list already marks. A Chapter with both
 * a narration problem and a gap lists both.
 */
export function buildProblems({ chapters, narration, gaps }: Input): Problem[] {
  const state = new Map((narration ?? []).map((n) => [n.id, n]));
  const out: Problem[] = [];
  for (const c of chapters) {
    const n = state.get(c.id);
    if (!c.excluded && n?.state === 'failed') {
      out.push({ id: `failed:${c.id}`, kind: 'failed', chapterId: c.id, chapterTitle: c.title, error: n.error });
    } else if (!c.excluded && n?.state === 'stale') {
      out.push({ id: `stale:${c.id}`, kind: 'stale', chapterId: c.id, chapterTitle: c.title });
    }
    const jump = gaps?.before.get(c.id);
    if (jump) {
      out.push({
        id: `gap:${c.id}`,
        kind: 'gap',
        chapterId: c.id,
        chapterTitle: c.title,
        ...('repeat' in jump ? { repeat: jump.repeat } : { missing: jump }),
      });
    }
  }
  return out;
}

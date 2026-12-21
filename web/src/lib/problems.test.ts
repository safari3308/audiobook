import { describe, expect, it } from 'vitest';
import type { ChapterStat } from '../api/books';
import type { ChapterNarration } from '../api/narration';
import { compileNumberPattern, DEFAULT_NUMBER_PATTERN, findGaps } from './chapterGaps';
import { buildProblems } from './problems';

const ch = (id: string, title: string, excluded = false): ChapterStat => ({ id, title, excluded, paragraphCount: 1, characterCount: 1 });
const nar = (id: string, state: ChapterNarration['state'], error?: string): ChapterNarration => ({ id, state, parts: 0, durationSeconds: 0, error });
const gapsOf = (chapters: ChapterStat[]) => findGaps(chapters, compileNumberPattern(DEFAULT_NUMBER_PATTERN));

describe('buildProblems', () => {
  it('is empty when nothing is wrong or nothing is loaded', () => {
    const chapters = [ch('a', 'Chương 1'), ch('b', 'Chương 2')];
    expect(buildProblems({ chapters, narration: [nar('a', 'ready'), nar('b', 'none')], gaps: gapsOf(chapters) })).toEqual([]);
    expect(buildProblems({ chapters, narration: null, gaps: null })).toEqual([]);
  });

  it('lists failed and stale audio with the error, in Chapter order', () => {
    const chapters = [ch('a', 'A'), ch('b', 'B'), ch('c', 'C')];
    const got = buildProblems({ chapters, narration: [nar('c', 'stale'), nar('a', 'failed', 'engine exploded'), nar('b', 'running')], gaps: null });
    expect(got.map((p) => p.id)).toEqual(['failed:a', 'stale:c']);
    expect(got[0].error).toBe('engine exploded');
  });

  it('skips excluded Chapters for narration problems but not for gaps', () => {
    const chapters = [ch('a', 'Chương 1'), ch('b', 'Chương 5', true)];
    const got = buildProblems({ chapters, narration: [nar('b', 'failed')], gaps: gapsOf(chapters) });
    expect(got.map((p) => p.id)).toEqual(['gap:b']);
  });

  it('reports a jump on the Chapter after it and a repeated number', () => {
    const chapters = [ch('a', 'Chương 1'), ch('b', 'Chương 4'), ch('c', 'Chương 4')];
    const got = buildProblems({ chapters, narration: null, gaps: gapsOf(chapters) });
    expect(got).toHaveLength(2);
    expect(got[0]).toMatchObject({ id: 'gap:b', missing: { from: 2, to: 3 } });
    expect(got[1]).toMatchObject({ id: 'gap:c', repeat: 4 });
  });

  it('lists both problems of one Chapter and keeps ids unique when titles repeat', () => {
    const chapters = [ch('a', 'Chương 1'), ch('b', 'Chương 3'), ch('c', 'Chương 3')];
    const got = buildProblems({ chapters, narration: [nar('b', 'stale')], gaps: gapsOf(chapters) });
    expect(got.map((p) => p.id)).toEqual(['stale:b', 'gap:b', 'gap:c']);
    expect(new Set(got.map((p) => p.id)).size).toBe(got.length);
  });
});

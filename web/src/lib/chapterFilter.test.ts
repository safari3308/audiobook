import { describe, expect, it } from 'vitest';
import type { ChapterNarration } from '../api/narration';
import { filterTitles, fold, visibleChapters } from './chapterFilter';

describe('fold', () => {
  it('removes diacritics and case, including đ', () => {
    expect(fold('Đầu Nguồn')).toBe('dau nguon');
    expect(fold('Dế Mèn')).toBe('de men');
  });
});

describe('filterTitles', () => {
  const items = [{ title: 'Chương 1: Đầu Nguồn' }, { title: 'Chương 2: Lá thư' }, { title: 'Mục Lục' }];
  it('keeps everything for an empty or blank query', () => {
    expect(filterTitles(items, '')).toBe(items);
    expect(filterTitles(items, '   ')).toBe(items);
  });
  it('matches without diacritics or case', () => {
    expect(filterTitles(items, 'dau nguon')).toEqual([items[0]]);
    expect(filterTitles(items, 'LA THU')).toEqual([items[1]]);
  });
  it('returns nothing when nothing matches', () => {
    expect(filterTitles(items, 'zzz')).toEqual([]);
  });
});

describe('visibleChapters', () => {
  const chapter = (id: string, title: string, excluded = false) => ({ id, title, excluded });
  const items = [chapter('a', 'Chương 1'), chapter('b', 'Chương 2'), chapter('c', 'Mục Lục', true), chapter('d', 'Chương 4')];
  const none = { before: new Map(), after: new Map() };
  const state = (id: string, s: ChapterNarration['state']): [string, ChapterNarration] => [id, { id, state: s, parts: 1, durationSeconds: 1 }];
  const ids = (options: Partial<Parameters<typeof visibleChapters>[1]>, keep?: string) => visibleChapters(items, { query: '', filter: 'all', gaps: none, ...options }, keep).map((i) => i.id);

  it('applies the title query and the gaps filter together', () => {
    const gaps = { before: new Map([['b', 1]]), after: new Map([['a', 1]]) };
    expect(ids({})).toEqual(['a', 'b', 'c', 'd']);
    expect(ids({ filter: 'gaps', gaps })).toEqual(['a', 'b']);
    expect(ids({ filter: 'gaps', gaps, query: 'chuong 2' })).toEqual(['b']);
    expect(ids({ filter: 'gaps', gaps, query: 'luc' })).toEqual([]);
  });

  it('filters by state; a chapter that is not narrated is only ever Text only or Leave out', () => {
    const narration = new Map([state('a', 'stale'), state('b', 'failed'), state('c', 'stale')]);
    expect(ids({ narration, filter: 'outdated' })).toEqual(['a']);
    expect(ids({ narration, filter: 'failed' })).toEqual(['b']);
    expect(ids({ narration, filter: 'not-narrated' })).toEqual(['d']);
    expect(ids({ narration, filter: 'leave-out' })).toEqual(['c']);
    expect(ids({ narration, filter: 'text-only' })).toEqual([]);
    expect(ids({ filter: 'not-narrated' })).toEqual(['a', 'b', 'd']); // nothing known yet
  });

  it('keeps the named chapter in a state filter, but not in a title search', () => {
    expect(ids({ filter: 'leave-out' }, 'b')).toEqual(['b', 'c']);
    expect(ids({ filter: 'leave-out', query: 'luc' }, 'b')).toEqual(['c']);
  });
});

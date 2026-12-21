import { describe, expect, it } from 'vitest';
import { filterTitles, fold, visibleChapters } from './chapterFilter';

describe('fold', () => {
  it('removes diacritics and case, including đ', () => {
    expect(fold('Đại Hoang')).toBe('dai hoang');
    expect(fold('Dế Mèn')).toBe('de men');
  });
});

describe('filterTitles', () => {
  const items = [{ title: 'Chương 1: Đại Hoang' }, { title: 'Chương 2: Cốt văn' }, { title: 'Mục Lục' }];
  it('keeps everything for an empty or blank query', () => {
    expect(filterTitles(items, '')).toBe(items);
    expect(filterTitles(items, '   ')).toBe(items);
  });
  it('matches without diacritics or case', () => {
    expect(filterTitles(items, 'dai hoang')).toEqual([items[0]]);
    expect(filterTitles(items, 'COT VAN')).toEqual([items[1]]);
  });
  it('returns nothing when nothing matches', () => {
    expect(filterTitles(items, 'zzz')).toEqual([]);
  });
});

describe('visibleChapters', () => {
  const items = [{ id: 'a', title: 'Chương 1' }, { id: 'b', title: 'Chương 2' }, { id: 'c', title: 'Mục Lục' }];
  it('applies the title query and the gaps filter together', () => {
    const gaps = { before: new Map([['b', 1]]), after: new Map([['a', 1]]) };
    expect(visibleChapters(items, '', undefined)).toEqual(items);
    expect(visibleChapters(items, '', gaps).map((i) => i.id)).toEqual(['a', 'b']);
    expect(visibleChapters(items, 'chuong 2', gaps).map((i) => i.id)).toEqual(['b']);
    expect(visibleChapters(items, 'luc', gaps)).toEqual([]);
  });
});

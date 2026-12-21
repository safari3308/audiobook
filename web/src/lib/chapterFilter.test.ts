import { describe, expect, it } from 'vitest';
import { filterTitles, fold } from './chapterFilter';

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

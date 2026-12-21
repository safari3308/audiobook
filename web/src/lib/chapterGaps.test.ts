import { describe, expect, it } from 'vitest';
import type { ChapterStat } from '../api/books';
import { DEFAULT_NUMBER_PATTERN, buildPreview, chapterNumber, compileNumberPattern, findGaps } from './chapterGaps';

const ch = (id: string, title: string): ChapterStat => ({ id, title, excluded: false, paragraphCount: 1, characterCount: 1 });
const re = compileNumberPattern(DEFAULT_NUMBER_PATTERN);

describe('chapterNumber', () => {
  it('reads Vietnamese and English titles, ignores others', () => {
    expect(chapterNumber('Chương 1544: Chiến công', re)).toBe(1544);
    expect(chapterNumber('chapter 7', re)).toBe(7);
    expect(chapterNumber('Lời nói đầu', re)).toBeNull();
    expect(chapterNumber('Chương 99999999999', re)).toBeNull();
    expect(chapterNumber('x', null)).toBeNull();
  });
  it('falls back to the first digits when the pattern has no group', () => {
    expect(chapterNumber('Phần 12 - 3', compileNumberPattern('Phần \\d+'))).toBe(12);
  });
  it('rejects blank and invalid patterns', () => {
    expect(compileNumberPattern('')).toBeNull();
    expect(compileNumberPattern('(')).toBeNull();
  });
});

describe('findGaps', () => {
  const list = [ch('a', 'Chương 1'), ch('b', 'Lời bạt'), ch('c', 'Chương 2'), ch('d', 'Chương 5'), ch('e', 'Chương 5'), ch('f', 'Chương 6')];
  it('marks jumps, repeats and skips unnumbered titles', () => {
    const g = findGaps(list, re);
    expect(g.count).toBe(2);
    expect(g.before.get('d')).toEqual({ from: 3, to: 4 });
    expect(g.after.get('c')).toEqual({ from: 3, to: 4 });
    expect(g.before.get('e')).toEqual({ repeat: 5 });
    expect(g.before.has('c')).toBe(false); // 'b' has no number, so c follows a (1 -> 2)
    expect(g.numbers.has('b')).toBe(false);
  });
  it('finds nothing without a pattern', () => {
    expect(findGaps(list, null).count).toBe(0);
  });
});

describe('buildPreview', () => {
  const list = [ch('a', 'Chương 10'), ch('b', 'Chương 14'), ch('c', 'Chương 20'), ch('d', 'Chương 23')];
  const gaps = findGaps(list, re);
  const m = (paragraph: number, number: number) => ({ paragraph, number, text: `Chương ${number}` });

  it('accepts headings that fill the jump exactly', () => {
    const p = buildPreview(list, gaps, new Map([['a', [m(3, 11), m(8, 12), m(9, 13)]]]));
    expect(p).toEqual([{ id: 'a', title: 'Chương 10', cuts: [3, 8, 9], numbers: [10, 11, 12, 13], problem: '' }]);
  });
  it('reports what is still wrong', () => {
    const scan = new Map([
      ['a', [m(3, 11), m(8, 12)]], // stops at 12, jump needs 13
      ['b', [m(2, 16), m(4, 17), m(6, 18), m(9, 19)]], // 15 is missing in the source
      ['c', [m(2, 0)]],
    ]);
    const p = buildPreview(list, gaps, scan);
    expect(p.map((i) => i.problem)).toEqual(['still-missing', 'sequence', 'no-number']);
  });
  it('skips chapters without a jump or without headings', () => {
    expect(buildPreview(list, gaps, new Map([['d', [m(1, 24)]]]))).toEqual([]);
    expect(buildPreview(list, gaps, new Map())).toEqual([]);
  });
});

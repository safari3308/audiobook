import { describe, expect, it } from 'vitest';
import type { ChapterStat } from '../api/books';
import { DEFAULT_NUMBER_PATTERN, chapterNumber, compileNumberPattern, findGaps } from './chapterGaps';

const ch = (id: string, title: string): ChapterStat => ({ id, title, excluded: false, paragraphCount: 1, characterCount: 1 });
const re = compileNumberPattern(DEFAULT_NUMBER_PATTERN);

describe('chapterNumber', () => {
  it('reads Vietnamese and English titles, ignores others', () => {
    expect(chapterNumber('Chương 1544: Chiến công', re)).toBe(1544);
    expect(chapterNumber('chapter 7', re)).toBe(7);
    expect(chapterNumber('Hồi 3', re)).toBe(3);
    expect(chapterNumber('Lời nói đầu', re)).toBeNull();
    expect(chapterNumber('Chương 99999999999', re)).toBeNull();
    expect(chapterNumber('x', null)).toBeNull();
  });
  it('takes "Hồi" for a chapter only when the number ends the heading', () => {
    for (const title of ['Hồi 12: Tắm', 'Hồi 12. Tắm', 'Hồi 12 - Tắm', 'Hồi 12 – Tắm', 'Hồi 12.']) expect(chapterNumber(title, re)).toBe(12);
    for (const text of ['Hồi 12 tuổi, bà đi làm', 'Hồi 12, 13 tuổi', 'Hồi 8:30 sáng', 'Hồi 10-12 tuổi', 'Hồi 12.000 năm trước']) expect(chapterNumber(text, re)).toBeNull();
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

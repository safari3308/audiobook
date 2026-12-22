import { describe, expect, it } from 'vitest';
import type { Paragraph } from '../api/books';
import { compileSearch, findMatches, highlight, rememberFind, rememberedFind } from './chapterSearch';

const para = (text: string): Paragraph => ({ kind: 'text', sentences: [{ id: 'x', text }] });

describe('chapterSearch', () => {
  it('compiles, rejects bad and empty-matching patterns', () => {
    expect(compileSearch('')).toEqual({ re: null, error: '' });
    expect(compileSearch('(').error).not.toBe('');
    expect(compileSearch('a*')).toEqual({ re: null, error: 'empty' });
    expect(compileSearch('^chương \\d+').re?.test('Chương 22')).toBe(true);
  });

  it('finds matching paragraphs repeatedly with a global regex', () => {
    const ps = [para('Chương 1'), para('nội dung'), para('Chương 2')];
    const { re } = compileSearch('^chương');
    expect(findMatches(ps, re)).toEqual([0, 2]);
    expect(findMatches(ps, re)).toEqual([0, 2]);
    expect(findMatches(ps, null)).toEqual([]);
  });

  it('highlights matches', () => {
    const { re } = compileSearch('ab|c');
    expect(highlight('xabyc', re)).toEqual([
      { text: 'x', hit: false },
      { text: 'ab', hit: true },
      { text: 'y', hit: false },
      { text: 'c', hit: true },
    ]);
    expect(highlight('none', re)).toEqual([{ text: 'none', hit: false }]);
    expect(highlight('', null)).toEqual([{ text: '', hit: false }]);
  });

  it('remembers the pattern and whether find is open, for one book', () => {
    rememberFind('b1', { pattern: 'x', open: true });
    expect(rememberedFind('b1')).toEqual({ pattern: 'x', open: true });
    expect(rememberedFind('b2')).toEqual({ pattern: '', open: false });
  });
});

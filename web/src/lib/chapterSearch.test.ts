import { describe, expect, it } from 'vitest';
import { compileSearch, findMatches, rememberFind, rememberedFind } from './chapterSearch';

describe('chapterSearch', () => {
  it('compiles, rejects bad and empty-matching patterns', () => {
    expect(compileSearch('')).toEqual({ re: null, error: '' });
    expect(compileSearch('(').error).not.toBe('');
    expect(compileSearch('a*')).toEqual({ re: null, error: 'empty' });
    expect(compileSearch('^chương \\d+').re?.test('Chương 22')).toBe(true);
  });

  it('finds matching paragraphs repeatedly with a global regex', () => {
    const ps = ['Chương 1', 'nội dung', 'Chương 2'];
    const { re } = compileSearch('^chương');
    expect(findMatches(ps, re)).toEqual([0, 2]);
    expect(findMatches(ps, re)).toEqual([0, 2]);
    expect(findMatches(ps, null)).toEqual([]);
  });

  it('remembers the pattern and whether find is open, for one book', () => {
    rememberFind('b1', { pattern: 'x', open: true });
    expect(rememberedFind('b1')).toEqual({ pattern: 'x', open: true });
    expect(rememberedFind('b2')).toEqual({ pattern: '', open: false });
  });
});

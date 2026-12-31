import { describe, expect, it } from 'vitest';
import type { MarkdownDiffRow } from '../api/books';
import { charDelta, countMarkdown, filterDiffRows, inlineDiff } from './markdownDiff';

describe('countMarkdown', () => {
  it('returns zero for empty and whitespace-only input', () => {
    expect(countMarkdown('')).toEqual({ chars: 0, words: 0 });
    expect(countMarkdown('   \n\t  ')).toEqual({ chars: 7, words: 0 });
  });

  it('counts Unicode code points and words including Vietnamese and emoji', () => {
    expect(countMarkdown('Xin chào thế giới')).toEqual({ chars: 17, words: 4 });
    expect(countMarkdown('a 𝔘 b')).toEqual({ chars: 5, words: 3 });
  });
});

describe('charDelta', () => {
  it('computes signed delta and rounded percentage', () => {
    expect(charDelta(100, 80)).toEqual({ delta: -20, percent: -20 });
    expect(charDelta(100, 115)).toEqual({ delta: 15, percent: 15 });
    expect(charDelta(100, 100)).toEqual({ delta: 0, percent: 0 });
    expect(charDelta(0, 50)).toEqual({ delta: 50, percent: 0 });
  });
});

describe('filterDiffRows', () => {
  const rows: MarkdownDiffRow[] = [
    { kind: 'unchanged', before: 'A', after: 'A', beforeIndex: 0, afterIndex: 0 },
    { kind: 'modified', before: 'B', after: 'C', beforeIndex: 1, afterIndex: 1 },
    { kind: 'added', after: 'D', afterIndex: 2 },
    { kind: 'removed', before: 'E', beforeIndex: 2 },
  ];

  it('hides unchanged rows by default and shows all when toggled on', () => {
    expect(filterDiffRows(rows, false).map((r) => r.kind)).toEqual(['modified', 'added', 'removed']);
    expect(filterDiffRows(rows, true).map((r) => r.kind)).toEqual(['unchanged', 'modified', 'added', 'removed']);
  });
});

describe('inlineDiff', () => {
  it('handles equal and empty strings', () => {
    expect(inlineDiff('', '')).toEqual({ before: [], after: [] });
    expect(inlineDiff('Hello', 'Hello')).toEqual({
      before: [{ kind: 'equal', text: 'Hello' }],
      after: [{ kind: 'equal', text: 'Hello' }],
    });
  });

  it('refines single-word typo or diacritic edits at character level', () => {
    const res = inlineDiff('Một câu truyên hay.', 'Một câu truyện hay.');
    expect(res.before.map((p) => p.text).join('')).toBe('Một câu truyên hay.');
    expect(res.after.map((p) => p.text).join('')).toBe('Một câu truyện hay.');
    expect(res.before.filter((p) => p.kind === 'removed').map((p) => p.text)).toEqual(['ê']);
    expect(res.after.filter((p) => p.kind === 'added').map((p) => p.text)).toEqual(['ệ']);
  });

  it('highlights multi-word insertions, deletions, and formatting markers', () => {
    const res = inlineDiff('She walked home quickly.', 'She **ran** home.');
    expect(res.before.map((p) => p.text).join('')).toBe('She walked home quickly.');
    expect(res.after.map((p) => p.text).join('')).toBe('She **ran** home.');
    expect(res.before.filter((p) => p.kind === 'removed').length).toBeGreaterThan(0);
    expect(res.after.filter((p) => p.kind === 'added').length).toBeGreaterThan(0);
  });

  it('handles pure insertion and pure deletion in the middle', () => {
    const added = inlineDiff('Hello world', 'Hello brave world');
    expect(added.before).toEqual([{ kind: 'equal', text: 'Hello world' }]);
    expect(added.after.some((p) => p.kind === 'added' && p.text.includes('brave'))).toBe(true);

    const removed = inlineDiff('Hello brave world', 'Hello world');
    expect(removed.after).toEqual([{ kind: 'equal', text: 'Hello world' }]);
    expect(removed.before.some((p) => p.kind === 'removed' && p.text.includes('brave'))).toBe(true);
  });

  it('falls back safely without hanging on very large token diffs', () => {
    const a = Array.from({ length: 250 }, (_, i) => `old${i}`).join(' ');
    const b = Array.from({ length: 250 }, (_, i) => `new${i}`).join(' ');
    const res = inlineDiff(a, b);
    expect(res.before).toEqual([{ kind: 'removed', text: a }]);
    expect(res.after).toEqual([{ kind: 'added', text: b }]);
  });
});

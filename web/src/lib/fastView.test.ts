import { describe, expect, it } from 'vitest';
import type { Block } from './editorText';
import {
  FAST_VIEW_MIN_CHARS,
  FAST_VIEW_MIN_PARAGRAPHS,
  chapterMetrics,
  highlightRanges,
  isLargeChapter,
} from './fastView';

const blocksOf = (count: number, text = 'a'): Block[] =>
  Array.from({ length: count }, () => ({ kind: 'text', text }));

describe('fastView', () => {
  it('computes paragraph and character metrics', () => {
    expect(chapterMetrics([])).toEqual({ paragraphs: 0, characters: 0 });
    expect(
      chapterMetrics([
        { kind: 'heading', text: 'Chapter 1' },
        { kind: 'text', text: 'Hello' },
        { kind: 'break', text: '' },
      ]),
    ).toEqual({ paragraphs: 3, characters: 14 });
  });

  it('detects large chapters at paragraph and character thresholds', () => {
    expect(isLargeChapter(blocksOf(FAST_VIEW_MIN_PARAGRAPHS - 1))).toBe(false);
    expect(isLargeChapter(blocksOf(FAST_VIEW_MIN_PARAGRAPHS))).toBe(true);

    expect(isLargeChapter([{ kind: 'text', text: 'x'.repeat(FAST_VIEW_MIN_CHARS - 1) }])).toBe(false);
    expect(isLargeChapter([{ kind: 'text', text: 'x'.repeat(FAST_VIEW_MIN_CHARS) }])).toBe(true);
  });

  it('returns a single unmatched segment when regex is null or has no matches', () => {
    expect(highlightRanges('hello world', null)).toEqual([{ from: 0, to: 11, matched: false }]);
    expect(highlightRanges('', null)).toEqual([{ from: 0, to: 0, matched: false }]);
    expect(highlightRanges('hello world', /xyz/gi)).toEqual([{ from: 0, to: 11, matched: false }]);
  });

  it('splits contiguous segments for multiple matches and resets lastIndex', () => {
    const re = /chương/gi;
    re.lastIndex = 5;
    expect(highlightRanges('Chương 1 và chương 2.', re)).toEqual([
      { from: 0, to: 6, matched: true },
      { from: 6, to: 12, matched: false },
      { from: 12, to: 18, matched: true },
      { from: 18, to: 21, matched: false },
    ]);
    expect(re.lastIndex).toBe(0);

    // Repeating with the same stateful regex yields the same segments.
    expect(highlightRanges('a Chương', re)).toEqual([
      { from: 0, to: 2, matched: false },
      { from: 2, to: 8, matched: true },
    ]);
  });

  it('handles non-global regexes and zero-length matches without looping forever', () => {
    expect(highlightRanges('foo bar foo', /foo/i)).toEqual([
      { from: 0, to: 3, matched: true },
      { from: 3, to: 8, matched: false },
      { from: 8, to: 11, matched: true },
    ]);
    expect(highlightRanges('aba', /a*/g)).toEqual([
      { from: 0, to: 1, matched: true },
      { from: 1, to: 2, matched: false },
      { from: 2, to: 3, matched: true },
    ]);
  });
});

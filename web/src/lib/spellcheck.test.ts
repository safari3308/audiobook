import { describe, expect, it } from 'vitest';
import type { SpellIssue } from '../api/spellcheck';
import {
  buildSpellReplacements,
  filterSpellIssues,
  groupIssuesByChapter,
  highlightSpellSegments,
  normalizeDictWord,
  paragraphOffsetToPmPos,
  replaceChapterIssues,
  withoutDictWord,
  type BlockDoc,
} from './spellcheck';

const issue = (over: Partial<SpellIssue> = {}): SpellIssue => ({
  id: 'i1',
  chapterId: 'c1',
  paragraphIndex: 0,
  start: 0,
  end: 3,
  original: 'teh',
  suggestions: ['the'],
  source: 'offline',
  kind: 'spelling',
  ...over,
});

describe('lib/spellcheck', () => {
  it('normalizes dictionary words with NFC, lowercase, and collapsed spaces', () => {
    expect(normalizeDictWord('  Sư\u0309   lý  ')).toBe('sử lý');
    expect(normalizeDictWord('API')).toBe('api');
  });

  it('filters issues by mode and session-ignored IDs', () => {
    const list = [
      issue({ id: 'a', source: 'offline' }),
      issue({ id: 'b', source: 'llm' }),
      issue({ id: 'c', source: 'offline' }),
    ];
    const ignored = new Set(['c']);
    expect(filterSpellIssues(list, 'all', ignored).map((i) => i.id)).toEqual(['a', 'b']);
    expect(filterSpellIssues(list, 'spelling', ignored).map((i) => i.id)).toEqual(['a']);
    expect(filterSpellIssues(list, 'context', ignored).map((i) => i.id)).toEqual(['b']);
  });

  it('groups issues following chapter order and appends unknown chapters at the end', () => {
    const list = [
      issue({ id: 'i2', chapterId: 'c2' }),
      issue({ id: 'i1', chapterId: 'c1' }),
      issue({ id: 'i3', chapterId: 'cx' }),
      issue({ id: 'i4', chapterId: 'c1' }),
    ];
    const groups = groupIssuesByChapter(list, [
      { id: 'c1', title: 'Chapter 1' },
      { id: 'c3', title: 'Chapter 3' },
      { id: 'c2', title: 'Chapter 2' },
    ]);
    expect(groups.map((g) => [g.chapterId, g.title, g.issues.length])).toEqual([
      ['c1', 'Chapter 1', 2],
      ['c2', 'Chapter 2', 1],
      ['cx', 'cx', 1],
    ]);
    expect(groupIssuesByChapter([], [{ id: 'c1', title: 'Chapter 1' }])).toEqual([]);
  });

  it('removes dictionary word matches case-insensitively and NFC-normalized', () => {
    const list = [
      issue({ id: 'a', original: 'Gandalf' }),
      issue({ id: 'b', original: 'sử lý' }),
      issue({ id: 'c', original: 'frodo' }),
    ];
    expect(withoutDictWord(list, 'gandalf').map((i) => i.id)).toEqual(['b', 'c']);
    expect(withoutDictWord(list, '   ').map((i) => i.id)).toEqual(['a', 'b', 'c']);
  });

  it('builds sorted non-overlapping replacements skipping no-op or suggestionless issues', () => {
    const list = [
      issue({ id: 'no-sug', paragraphIndex: 0, start: 0, end: 2, suggestions: [] }),
      issue({ id: 'same', paragraphIndex: 0, start: 3, end: 6, original: 'foo', suggestions: ['foo'] }),
      issue({ id: 'bad', paragraphIndex: 0, start: 5, end: 5, suggestions: ['x'] }),
      issue({ id: 'p2', paragraphIndex: 2, start: 0, end: 3, original: 'aaa', suggestions: ['bbb'] }),
      issue({ id: 'p1a', paragraphIndex: 1, start: 2, end: 6, original: 'abcd', suggestions: ['ABCD'] }),
      issue({ id: 'p1-overlap', paragraphIndex: 1, start: 4, end: 8, original: 'cdef', suggestions: ['CDEF'] }),
      issue({ id: 'p1b', paragraphIndex: 1, start: 6, end: 9, original: 'efg', suggestions: ['EFG'] }),
    ];
    expect(buildSpellReplacements(list)).toEqual([
      { paragraphIndex: 1, start: 2, end: 6, original: 'abcd', replacement: 'ABCD' },
      { paragraphIndex: 1, start: 6, end: 9, original: 'efg', replacement: 'EFG' },
      { paragraphIndex: 2, start: 0, end: 3, original: 'aaa', replacement: 'bbb' },
    ]);
  });

  it('maps paragraph UTF-16 offsets to ProseMirror positions with lead offset and bounds checks', () => {
    const doc: BlockDoc = {
      childCount: 3,
      child: (i) => {
        if (i === 1) return { isTextblock: false, nodeSize: 1, content: { size: 0 } };
        return { isTextblock: true, nodeSize: 12, content: { size: 10 } };
      },
    };
    expect(paragraphOffsetToPmPos(doc, 0, 2, 5)).toEqual({ from: 3, to: 6 });
    expect(paragraphOffsetToPmPos(doc, 2, 1, 4)).toEqual({ from: 15, to: 18 });
    expect(paragraphOffsetToPmPos(doc, 1, 0, 3, 1)).toEqual({ from: 1, to: 4 });
    expect(paragraphOffsetToPmPos(doc, 0, 0, 3, 1)).toBeNull();
    expect(paragraphOffsetToPmPos(doc, 1, 0, 2)).toBeNull();
    expect(paragraphOffsetToPmPos(doc, 0, 0, 11)).toBeNull();
    expect(paragraphOffsetToPmPos(doc, 0, -1, 2)).toBeNull();
    expect(paragraphOffsetToPmPos(doc, 0, 5, 5)).toBeNull();
    expect(paragraphOffsetToPmPos(doc, 5, 0, 2)).toBeNull();
  });

  it('replaces one chapter slice inside book-wide issues', () => {
    const existing = [
      issue({ id: '1', chapterId: 'c1' }),
      issue({ id: '2', chapterId: 'c2' }),
    ];
    expect(replaceChapterIssues(existing, 'c1', [issue({ id: '3', chapterId: 'c1' })]).map((i) => i.id)).toEqual(['2', '3']);
  });

  it('splits find highlight ranges around a jumped spell issue span', () => {
    expect(
      highlightSpellSegments(
        'hello world test',
        [
          { from: 0, to: 5, matched: false },
          { from: 5, to: 11, matched: true },
          { from: 11, to: 16, matched: false },
        ],
        { start: 6, end: 11 }
      )
    ).toEqual([
      { from: 0, to: 5, matched: false, spell: false },
      { from: 5, to: 6, matched: true, spell: false },
      { from: 6, to: 11, matched: true, spell: true },
      { from: 11, to: 16, matched: false, spell: false },
    ]);
    expect(highlightSpellSegments('abc', [{ from: 0, to: 3, matched: false }], null)).toEqual([
      { from: 0, to: 3, matched: false, spell: false },
    ]);
    expect(highlightSpellSegments('abc', [{ from: 0, to: 3, matched: false }], { start: 1, end: 2 })).toEqual([
      { from: 0, to: 1, matched: false, spell: false },
      { from: 1, to: 2, matched: false, spell: true },
      { from: 2, to: 3, matched: false, spell: false },
    ]);
  });
});

import { describe, expect, it } from 'vitest';
import type { ChapterStat } from '../api/books';
import {
  appendDraftPart,
  createDraftPart,
  moveItem,
  rangeStats,
  splittableChapters,
  suggestSplitParts,
  validateSplitDraft,
} from './splitBook';

const ch = (id: string, title: string, over: Partial<ChapterStat> = {}): ChapterStat => ({
  id,
  title,
  excluded: false,
  paragraphCount: 5,
  characterCount: 100,
  ...over,
});

describe('splitBook helpers', () => {
  const chapters: ChapterStat[] = [
    ch('intro', 'Introduction', { kind: 'introduction', characterCount: 50 }),
    ch('c1', 'Q.1 - Ch 1', { characterCount: 200 }),
    ch('c2', 'Q.1 - Ch 2', { excluded: true, characterCount: 300 }), // leave out
    ch('c3', 'Q.1 - Ch 3', { excluded: true, textOnly: true, characterCount: 150 }), // text only
    ch('c4', 'Q.2 - Ch 1', { characterCount: 400 }),
    ch('c5', 'Q.2 - Ch 2', { characterCount: 500 }),
  ];

  it('filters introduction chapters and computes range stats', () => {
    expect(splittableChapters(chapters).map((c) => c.id)).toEqual(['c1', 'c2', 'c3', 'c4', 'c5']);
    expect(rangeStats(chapters, 'c1', 'c3', true)).toEqual({
      chapterCount: 3,
      includedCount: 2,
      characterCount: 350,
      valid: true,
    });
    expect(rangeStats(chapters, 'c1', 'c3', false)).toEqual({
      chapterCount: 3,
      includedCount: 3,
      characterCount: 650,
      valid: true,
    });
    // Intro inside range is ignored even if selected directly
    expect(rangeStats(chapters, 'intro', 'c1', true)).toEqual({
      chapterCount: 1,
      includedCount: 1,
      characterCount: 200,
      valid: true,
    });
    // Reversed or missing endpoints are invalid
    expect(rangeStats(chapters, 'c4', 'c1', true).valid).toBe(false);
    expect(rangeStats(chapters, 'missing', 'c1', true).valid).toBe(false);
  });

  it('validates draft parts and builds API request payloads', () => {
    const validPart = createDraftPart(chapters, {
      title: '  Vol 1  ',
      startChapterId: 'c1',
      endChapterId: 'c3',
      series: '  Epic  ',
      seriesIndex: '1.5',
    });
    const noSeries = createDraftPart(chapters, {
      title: 'Vol 2',
      startChapterId: 'c4',
      endChapterId: 'c5',
      series: '   ',
      seriesIndex: '2',
    });
    const ok = validateSplitDraft([validPart, noSeries], chapters, true);
    expect(ok.valid).toBe(true);
    expect(ok.requestParts).toEqual([
      { title: 'Vol 1', startChapterId: 'c1', endChapterId: 'c3', series: 'Epic', seriesIndex: 1.5 },
      { title: 'Vol 2', startChapterId: 'c4', endChapterId: 'c5' },
    ]);

    expect(validateSplitDraft([], chapters, true).valid).toBe(false);
    expect(validateSplitDraft([{ ...validPart, title: '  ' }], chapters, true).partErrors[validPart.id]).toBe('title');
    expect(
      validateSplitDraft([{ ...validPart, series: 'x'.repeat(201) }], chapters, true).partErrors[validPart.id],
    ).toBe('seriesLength');
    expect(
      validateSplitDraft([{ ...validPart, seriesIndex: '-2' }], chapters, true).partErrors[validPart.id],
    ).toBe('seriesIndex');
    expect(
      validateSplitDraft([{ ...validPart, startChapterId: 'c5', endChapterId: 'c1' }], chapters, true).partErrors[
        validPart.id
      ],
    ).toBe('range');
    expect(
      validateSplitDraft([{ ...validPart, startChapterId: 'c2', endChapterId: 'c2' }], chapters, true).partErrors[
        validPart.id
      ],
    ).toBe('empty');
    expect(
      validateSplitDraft([{ ...validPart, startChapterId: 'c2', endChapterId: 'c2' }], chapters, false).valid,
    ).toBe(true);
  });

  it('appends sequential parts and reorders items immutably', () => {
    const first = createDraftPart(chapters, { title: 'Part 1', startChapterId: 'c1', endChapterId: 'c3' });
    const next = appendDraftPart([first], chapters, 'Saga', '');
    expect(next.startChapterId).toBe('c4');
    expect(next.endChapterId).toBe('c5');
    expect(next.series).toBe('Saga');
    expect(next.seriesIndex).toBe('2');

    const arr = ['a', 'b', 'c'];
    expect(moveItem(arr, 0, 2)).toEqual(['b', 'c', 'a']);
    expect(moveItem(arr, 2, 0)).toEqual(['c', 'a', 'b']);
    expect(moveItem(arr, 0, -1)).toEqual(['a', 'b', 'c']);
    expect(arr).toEqual(['a', 'b', 'c']);
  });

  it('suggests split parts from repeated volume prefixes', () => {
    const qParts = suggestSplitParts(chapters, 'Saga', 'My Series');
    expect(qParts).toHaveLength(2);
    expect(qParts[0]).toMatchObject({
      title: 'Saga - Q.1',
      startChapterId: 'c1',
      endChapterId: 'c3',
      series: 'My Series',
      seriesIndex: '1',
    });
    expect(qParts[1]).toMatchObject({
      title: 'Saga - Q.2',
      startChapterId: 'c4',
      endChapterId: 'c5',
      series: 'My Series',
      seriesIndex: '2',
    });

    const vnChapters = [
      ch('a1', 'Quyển 1: Mở đầu'),
      ch('a2', 'Chương 1'), // unprefixed chapter stays in Quyển 1
      ch('b1', 'Quyển 2: Tiếp theo'),
      ch('b2', 'Chương 2'),
    ];
    const vnParts = suggestSplitParts(vnChapters, 'Truyện');
    expect(vnParts).toHaveLength(2);
    expect(vnParts[0]).toMatchObject({ title: 'Truyện - Quyển 1', startChapterId: 'a1', endChapterId: 'a2', seriesIndex: '1' });
    expect(vnParts[1]).toMatchObject({ title: 'Truyện - Quyển 2', startChapterId: 'b1', endChapterId: 'b2', seriesIndex: '2' });

    const enChapters = [ch('1', 'Book 1 - Start'), ch('2', 'Book 2 - Next')];
    expect(suggestSplitParts(enChapters, 'Novel').map((p) => p.title)).toEqual(['Novel - Book 1', 'Novel - Book 2']);

    const partChapters = [ch('1', 'Part 1: One'), ch('2', 'Part 2.5: Two')];
    expect(suggestSplitParts(partChapters, 'Tale').map((p) => p.seriesIndex)).toEqual(['1', '2.5']);

    const tapChapters = [ch('1', 'Tập 1 - A'), ch('2', 'Tập 2 - B')];
    expect(suggestSplitParts(tapChapters, '').map((p) => p.title)).toEqual(['Tập 1', 'Tập 2']);

    // Single volume or unprefixed chapters return []
    expect(suggestSplitParts([ch('1', 'Part 1 - Only'), ch('2', 'Chapter 2')], 'One')).toEqual([]);
    expect(suggestSplitParts([ch('1', 'Chapter 1'), ch('2', 'Chapter 2')], 'Plain')).toEqual([]);
  });
});

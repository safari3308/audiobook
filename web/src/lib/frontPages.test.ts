import { describe, expect, it } from 'vitest';
import type { ChapterStat, FrontPages } from '../api/books';
import { applyDetails, buildFront, chooseDetail, cleanTitle, noFrontChoices } from './frontPages';

const chapter = (id: string, title: string, extra: Partial<ChapterStat> = {}): ChapterStat => ({ id, title, excluded: false, paragraphCount: 3, characterCount: 100, ...extra });
const book = (extra = {}) => ({ title: 'Đường Về', author: '', language: 'vi' as const, contributors: [], credits: '', ...extra });
const found: FrontPages = {
  pages: [{ id: 'c1', kind: 'contents', snippet: 'Mục lục' }, { id: 'c2', kind: 'information', snippet: 'Tác giả', ads: ['Zalo 0900 000 000'] }],
  details: [
    { chapter: 'c2', field: 'title', value: 'Đường Về' },
    { chapter: 'c2', field: 'author', value: 'Nguyễn Mẫu' },
    { chapter: 'c2', field: 'author', value: 'Trần Khác' },
    { chapter: 'c2', field: 'translator', value: 'Lê Thử' },
    { chapter: 'c2', field: 'translator', value: 'Phạm Hai' },
    { chapter: 'c2', field: 'editor', value: 'Vũ Ba' },
    { chapter: 'c2', field: 'source', value: 'example.com', flagged: true },
    { chapter: 'gone', field: 'editor', value: 'Không Còn' },
  ],
};
const chapters = [chapter('c1', 'Mục lục'), chapter('c2', 'Thông tin')];
const ticked = (rows: { value: string; ticked: boolean }[]) => rows.filter((r) => r.ticked).map((r) => r.value);

describe('cleanTitle', () => {
  it('drops the mark of the program that made the file', () => {
    for (const title of ['Đường Về - Created with ExampleTool 2.0', 'Đường Về (created with x)', 'Đường Về | File was created with y'])
      expect(cleanTitle(title)).toBe('Đường Về');
    expect(cleanTitle('Đường Về')).toBeNull();
    expect(cleanTitle('Created with love')).toBeNull();
  });
});

describe('buildFront', () => {
  it('ticks only what the Book does not say yet, one title or author, and never advertising', () => {
    const front = buildFront(found, chapters, book(), noFrontChoices);
    expect(front.pages.map((p) => [p.id, p.ticked, p.ads.length])).toEqual([['c1', true, 0], ['c2', true, 1]]);
    // The title is already the Book's, and a Chapter that is gone says nothing.
    expect(front.details.map((d) => d.value)).toEqual(['Nguyễn Mẫu', 'Trần Khác', 'Lê Thử', 'Phạm Hai', 'Vũ Ba', 'example.com']);
    expect(ticked(front.details)).toEqual(['Nguyễn Mẫu', 'Lê Thử', 'Phạm Hai', 'Vũ Ba']);
    expect(front.offered).toBe(2);
  });

  it('lists, without ticking, a page with prose and a value that holds another label', () => {
    const front = buildFront(
      { pages: [{ id: 'c2', kind: 'information', snippet: 'Lời người dịch', prose: true }], details: [{ chapter: 'c2', field: 'author', value: 'Hoa Dịch giả Tâm', mixed: true }] },
      chapters,
      book(),
      noFrontChoices
    );
    expect(front.pages.map((p) => [p.prose, p.ticked])).toEqual([[true, false]]);
    expect(front.details.map((d) => [d.mixed, d.ticked])).toEqual([[true, false]]);
    expect(front.offered).toBe(1);
  });

  it('keeps what the author already wrote, and hides what is known', () => {
    const front = buildFront(found, chapters, book({ author: 'Đã Có', contributors: [{ name: 'lê thử', role: 'trl' }], credits: 'Nguồn: example.com' }), noFrontChoices);
    expect(front.details.map((d) => [d.value, d.ticked, d.present])).toEqual([
      ['Nguyễn Mẫu', false, 'Đã Có'], ['Trần Khác', false, 'Đã Có'], ['Phạm Hai', false, 'lê thử'], ['Vũ Ba', true, ''],
    ]);
  });

  it('proposes a title without the converter mark, unticked', () => {
    const front = buildFront({ pages: [], details: [] }, chapters, book({ title: 'Đường Về - created with X' }), noFrontChoices);
    expect(front.details).toMatchObject([{ field: 'title', value: 'Đường Về', ticked: false }]);
    expect(front.offered).toBe(0);
  });

  it('leaves out excluded pages and offers a lone ticked detail', () => {
    const front = buildFront(found, [chapter('c1', 'Mục lục', { excluded: true }), chapter('c2', 'Thông tin', { excluded: true })], book(), noFrontChoices);
    expect(front.pages).toEqual([]);
    expect(front.offered).toBe(1);
    expect(buildFront(undefined, chapters, book(), noFrontChoices)).toEqual({ pages: [], details: [], offered: 0 });
  });

  it('keeps one author ticked, but any number of translators', () => {
    let choices = noFrontChoices;
    const rows = () => buildFront(found, chapters, book(), choices).details;
    choices = chooseDetail(choices, rows(), rows()[1], true);
    expect(ticked(rows())).toEqual(['Trần Khác', 'Lê Thử', 'Phạm Hai', 'Vũ Ba']);
    choices = chooseDetail(choices, rows(), rows()[2], false);
    expect(ticked(rows())).toEqual(['Trần Khác', 'Phạm Hai', 'Vũ Ba']);
  });
});

describe('applyDetails', () => {
  it('adds the ticked lines to the details that are there', () => {
    const present = book({ contributors: [{ name: 'Cũ', role: 'ill' as const }], credits: 'Đã ghi' });
    const rows = buildFront(found, chapters, present, noFrontChoices).details.map((d) => ({ ...d, ticked: true }));
    expect(applyDetails(present, rows.filter((r) => r.value !== 'Trần Khác'))).toEqual({
      title: 'Đường Về', author: 'Nguyễn Mẫu', language: 'vi', credits: 'Đã ghi\nNguồn: example.com',
      contributors: [{ name: 'Cũ', role: 'ill' }, { name: 'Lê Thử', role: 'trl' }, { name: 'Phạm Hai', role: 'trl' }, { name: 'Vũ Ba', role: 'edt' }],
    });
    expect(applyDetails(book({ language: 'en' }), [{ ...rows[0], field: 'source', value: 's', ticked: true }, { ...rows[0], field: 'title', value: 'New', ticked: true }])).toMatchObject({ title: 'New', credits: 'Source: s' });
    expect(applyDetails(present, rows.map((r) => ({ ...r, ticked: false })))).toBeNull();
  });
});

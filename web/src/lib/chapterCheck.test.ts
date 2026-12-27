import { describe, expect, it } from 'vitest';
import type { ChapterStat, ScanMatch, ScanResult } from '../api/books';
import { buildGroups, buildResult, buildSplit, choose, cutView, headingTitle, headingUpTo, openingProposal, rejected, type Choice, type HeadingRow } from './chapterCheck';
import { DEFAULT_NUMBER_PATTERN, compileNumberPattern } from './chapterGaps';

const re = compileNumberPattern(DEFAULT_NUMBER_PATTERN);
const ch = (id: string, title: string, excluded = false): ChapterStat => ({ id, title, excluded, paragraphCount: 1, characterCount: 1 });
const match = (number: number, extra: Partial<ScanMatch> = {}): ScanMatch => ({
  paragraph: number, offset: 0, headingEnd: 8, number, text: `Chương ${number}`, title: `Chương ${number}`, before: '', after: '', hash: `h${number}`, ticked: true, ...extra,
});
const scan = (chapters: ScanResult['chapters'], heading = ''): ScanResult => ({ chapters, first: { id: 'a', heading } });

describe('headingTitle', () => {
  it('drops the punctuation that separated a heading from the text, and shortens like the server', () => {
    expect(headingTitle('Chương 5:')).toBe('Chương 5');
    expect(headingTitle('Chương 5 -')).toBe('Chương 5');
    expect(headingTitle('Chương 5: Bên giếng.')).toBe('Chương 5: Bên giếng');
    expect(headingTitle('Chương 5: Rồi sao...')).toBe('Chương 5: Rồi sao...');
    expect(headingTitle('Đi mãi, '.repeat(20))).toBe(`${'Đi mãi, '.repeat(10).trim().slice(0, -1)}…`);
  });
});

describe('buildGroups', () => {
  it('applies the choices of the author', () => {
    const m = match(2, { before: 'trước' });
    const groups = buildGroups(scan([{ id: 'a', matches: [m, match(3)] }]), [ch('a', 'Chương 1')], [{ chapterId: 'a', match: m, ticked: false }]);
    expect(groups[0].title).toBe('Chương 1');
    expect(groups[0].rows.map((r) => r.ticked)).toEqual([false, true]);
  });
  it('ends a heading where the next ticked one of its paragraph starts', () => {
    const text = 'Chương 5: A Chương 6: B';
    const five = match(5, { paragraph: 1, headingEnd: 23, title: text });
    const six = match(6, { paragraph: 1, offset: 12, headingEnd: 23, title: 'Chương 6: B', before: text.slice(0, 11), ticked: false });
    const input = scan([{ id: 'a', matches: [five, six] }]);
    expect(buildGroups(input, [], [])[0].rows[0]).toMatchObject({ title: text, headingEnd: 23 });
    const [first] = buildGroups(input, [], [{ chapterId: 'a', match: six, ticked: true }])[0].rows;
    expect(first).toMatchObject({ title: 'Chương 5: A', headingEnd: 12, limit: 12 });
  });
});

describe('choices', () => {
  const two = match(2, { paragraph: 5, before: 'Đêm xuống.', after: 'Trời mưa.' });
  const no: Choice = { chapterId: 'a', match: two, ticked: false };
  const ticksOf = (choices: Choice[], ...chapters: ScanResult['chapters']) => buildGroups(scan(chapters), [], choices).flatMap((g) => g.rows.map((r) => r.ticked));

  it('follow a heading that an edit or a split moved', () => {
    expect(ticksOf([no], { id: 'a', matches: [{ ...two, paragraph: 4, before: 'Khác.' }] })).toEqual([false]);
    expect(ticksOf([no], { id: 'a', matches: [{ ...two, after: 'Khác.' }] })).toEqual([false]);
    // Now in a new Chapter, and the cuts around it shortened the text next to it.
    expect(ticksOf([no], { id: 'n', matches: [{ ...two, paragraph: 1, hash: 'x', before: 'xuống.', after: '' }] })).toEqual([false]);
  });
  it('do not pass to another heading', () => {
    expect(ticksOf([no], { id: 'a', matches: [{ ...two, hash: 'x', title: 'Chương 2: Khác' }] })).toEqual([true]);
    const twin = { ...two, paragraph: 9, before: 'Sáng ra.', after: 'Nắng lên.' };
    expect(ticksOf([no], { id: 'a', matches: [twin] })).toEqual([true]);
    expect(ticksOf([no], { id: 'a', matches: [{ ...twin, paragraph: 5 }, { ...two, paragraph: 8 }] })).toEqual([true, false]);
    // Two alike: the one that has more in common.
    expect(ticksOf([no], { id: 'b', matches: [{ ...two, hash: 'x', after: 'Khác.' }] }, { id: 'c', matches: [{ ...two, paragraph: 7 }] })).toEqual([true, false]);
  });
  it('forget the end of a heading when its paragraph changed, but not that it is unwanted', () => {
    const ended = { headingEnd: 20, title: 'Chương 2: Cũ', after: 'x' };
    const choices: Choice[] = [{ ...no, end: ended }];
    const row = (m: ScanMatch) => buildGroups(scan([{ id: 'a', matches: [m] }]), [], choices)[0].rows[0];
    expect(row({ ...two, paragraph: 4 })).toMatchObject({ ...ended, ticked: false });
    const changed = row({ ...two, hash: 'new' });
    expect(changed).toMatchObject({ title: two.title, headingEnd: two.headingEnd, after: two.after, ticked: false });
    // The next change to the row does not bring it back.
    expect(choose(choices, [changed], { ticked: true })).toEqual([{ chapterId: 'a', match: { ...two, hash: 'new' }, ticked: true, end: undefined }]);
  });
  it('keep after a split only what the author did not want', () => {
    expect(rejected([no, { ...no, ticked: true }, { chapterId: 'a', match: two, end: { headingEnd: 9, title: 'x', after: '' } }])).toEqual([no]);
  });
});

describe('openingProposal', () => {
  const book = { title: 'Dế Mèn', sourceFileName: 'de-men.txt', language: 'vi' };
  const propose = (title: string, numbers = [1, 2], extra = {}) => openingProposal({ book, first: ch('a', title), opens: '', numbers, re, ...extra });
  it('names the opening pages only over a borrowed title', () => {
    for (const title of ['Dế Mèn', 'dế mèn ', 'de-men', 'de-men.txt', 'Chương 1']) expect(propose(title)).toEqual({ title: 'Phần mở đầu', leftOut: true });
    expect(propose('Lời tựa')).toEqual({ title: 'Lời tựa', leftOut: true });
    expect(propose('Dế Mèn', [1], { book: { ...book, language: 'en' } })?.title).toBe('Front matter');
    // A first Chapter the author set to Text only is not left out by the proposal.
    expect(propose('Lời tựa', [1], { first: { ...ch('c1', 'Lời tựa', true), textOnly: true } })?.leftOut).toBe(false);
  });
  it('leaves a real first Chapter alone', () => {
    expect(propose('Chương 1: Đầu', [2, 3])).toBeNull();
    expect(propose('Chương 1: Đầu', [2], { opens: 'Chương 1: Đầu' })).toBeNull();
    expect(propose('Dế Mèn', [])).toBeNull();
    expect(propose('Dế Mèn', [1], { first: undefined })).toBeNull();
  });
  it('names a first Chapter after the heading it opens with, and keeps it in the narration', () => {
    expect(propose('de-men', [2], { opens: 'Chương 1: Đầu' })).toEqual({ title: 'Chương 1: Đầu', leftOut: false });
  });
});

describe('buildResult', () => {
  const chapters = [ch('a', 'sách'), ch('b', 'Chương 3'), ch('c', 'Chương 4'), ch('d', 'Chương 5'), ch('e', 'Chương 7')];
  it('shows the Chapters around a change and what is still wrong', () => {
    const groups = buildGroups(scan([{ id: 'a', matches: [match(1), match(3)] }]), chapters, []);
    const { rows, problems } = buildResult({ chapters, groups, first: { title: 'Phần mở đầu', choice: 'leaveOut' }, re });
    expect(rows.map((r) => [r.kind, r.before, r.after])).toEqual([
      ['changed', 'sách', 'Phần mở đầu'],
      ['new', '', 'Chương 1'],
      ['new', '', 'Chương 3'],
      ['same', 'Chương 3', 'Chương 3'],
      ['skip', '', ''],
      ['same', 'Chương 5', 'Chương 5'], // next to a jump that was there before
      ['same', 'Chương 7', 'Chương 7'],
    ]);
    expect(rows[0].choice).toBe('leaveOut');
    expect(rows[2].problem).toEqual({ from: 2, to: 2 });
    expect(rows[3].problem).toEqual({ repeat: 3 });
    expect(problems).toBe(3);
  });
  it('shows only what is wrong when nothing is selected', () => {
    expect(buildResult({ chapters, groups: [], first: null, re }).rows.map((r) => r.after)).toEqual(['', 'Chương 5', 'Chương 7']);
    expect(buildResult({ chapters: chapters.slice(0, 4), groups: [], first: null, re })).toEqual({ rows: [], problems: 0, skipped: 0 });
  });
  it('includes the Chapters behind opening pages, and counts the ones that narration would skip', () => {
    const groups = buildGroups(scan([{ id: 'a', matches: [match(1), match(2)] }]), chapters, []);
    const of = (openingPages?: boolean) => buildResult({ chapters: [{ ...chapters[0], excluded: true, openingPages }, ...chapters.slice(1)], groups, first: null, re });
    expect(of(true).skipped).toBe(0);
    expect(of(true).rows.slice(0, 3).map((r) => r.choice)).toEqual(['leaveOut', 'narrate', 'narrate']);
    expect(of().skipped).toBe(2);
    expect(of().rows.slice(0, 3).map((r) => r.choice)).toEqual(['leaveOut', 'leaveOut', 'leaveOut']);
  });
  it('marks what is left out before a change', () => {
    const groups = buildGroups(scan([{ id: 'd', matches: [match(6)] }]), chapters, []);
    const { rows, problems } = buildResult({ chapters, groups, first: null, re });
    expect(rows.map((r) => r.kind)).toEqual(['skip', 'same', 'changed', 'new', 'same']);
    expect(problems).toBe(0);
  });
});

it('buildSplit sends what is ticked, with the text the author saw', () => {
  const groups = buildGroups(scan([{ id: 'a', matches: [match(1), match(2, { ticked: false })] }, { id: 'b', matches: [match(4, { ticked: false })] }]), [], []);
  const cuts = [{ chapter: 'a', cuts: [{ paragraph: 1, offset: 0, headingEnd: 8, text: 'Chương 1', hash: 'h1' }] }];
  expect(buildSplit(groups, null)).toEqual({ cuts });
  expect(buildSplit(groups, { title: 'x', choice: 'text', openingPages: true })).toEqual({ cuts, first: { title: 'x', choice: 'text', openingPages: true } });
});

describe('the place of a heading', () => {
  const row = (extra: Partial<HeadingRow> & { offset: number }): HeadingRow => ({
    key: 'k', chapterId: 'a', ticked: true, title: '', headingEnd: extra.offset + 8, after: '', match: match(5, { offset: extra.offset }), ...extra,
  });
  it('gives the words a heading can end at, counting an emoji as one character', () => {
    const view = cutView('Hết 😀. Chương 5: Bên giếng', row({ offset: 7 }));
    expect(view).toEqual({
      before: 'Hết 😀. ',
      words: [{ text: 'Chương 5:', end: 16, space: true }, { text: 'Bên', end: 20, space: true }, { text: 'giếng', end: 26, space: false }],
      after: '',
    });
    expect(headingUpTo('Hết 😀. Chương 5: Bên giếng rồi đi', 7, 20)).toEqual({ headingEnd: 20, title: 'Chương 5: Bên', after: 'giếng rồi đi' });
    expect(headingUpTo('Chương 5.', 0, 9).title).toBe('Chương 5.'); // a whole paragraph is titled like any Split
  });
  it('stops at the next heading and shortens long text', () => {
    const long = `${'xa '.repeat(200)}Chương 5 ${'gần '.repeat(300)}`.trim();
    const view = cutView(long, row({ offset: 600 }));
    expect(view?.before.startsWith('…')).toBe(true);
    expect(view?.after.endsWith('…')).toBe(true);
    expect(view!.words.length).toBeLessThan(60);
    expect(cutView('Chương 5 A Chương 6', row({ offset: 0, limit: 11 }))).toMatchObject({ words: [{ text: 'Chương 5' }, { text: 'A' }], after: 'Chương 6' });
  });
  it('is null when the text changed', () => {
    expect(cutView('Khác rồi', row({ offset: 0 }))).toBeNull();
  });
});

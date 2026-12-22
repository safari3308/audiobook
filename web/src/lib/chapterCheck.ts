import type { BulkSplit, ChapterStat, ScanMatch, ScanResult } from '../api/books';
import { chapterNumber, findGaps } from './chapterGaps';

/** What the author changed about a match: whether it is used, and where its heading ends. */
export interface Choice {
  ticked?: boolean;
  headingEnd?: number;
  /** The title that heading end gives, and the text that follows it. */
  title?: string;
  after?: string;
}

/** One heading found, as the review shows it. */
export interface HeadingRow {
  key: string;
  chapterId: string;
  match: ScanMatch;
  ticked: boolean;
  title: string;
  headingEnd: number;
  /** The text just after the heading. */
  after: string;
  /** Where the next ticked heading of the same paragraph starts; this heading cannot reach past it. */
  limit?: number;
}

export interface HeadingGroup {
  chapterId: string;
  title: string;
  rows: HeadingRow[];
}

/** Stays the same across searches as long as the same text is found at the same place. */
export const matchKey = (chapterId: string, m: ScanMatch) => `${chapterId}:${m.paragraph}:${m.offset}:${m.text}`;

const MAX_TITLE = 80;

/** The title a heading gives that is only a part of its paragraph, by the rules of the server (book.titleOf). */
export function headingTitle(text: string): string {
  const raw = text.replace(/[ :;,\-–—]+$/, '') || text;
  return shorten(raw.endsWith('.') && !raw.endsWith('..') && raw.length > 1 ? raw.slice(0, -1) : raw);
}

function shorten(raw: string): string {
  const chars = [...raw.trim().replace(/\s+/g, ' ')];
  if (chars.length <= MAX_TITLE) return chars.join('');
  let cut = chars.slice(0, MAX_TITLE).join('');
  if (chars[MAX_TITLE] !== ' ' && cut.lastIndexOf(' ') > 0) cut = cut.slice(0, cut.lastIndexOf(' '));
  return `${cut.replace(/[ ,;:.]+$/, '') || cut}…`;
}

/** The headings found, by the Chapter that holds them, with the author's choices applied. */
export function buildGroups(scan: ScanResult, chapters: ChapterStat[], choices: ReadonlyMap<string, Choice>): HeadingGroup[] {
  const titles = new Map(chapters.map((c) => [c.id, c.title]));
  return scan.chapters.map((c) => {
    const rows = c.matches.map((match): HeadingRow => {
      const key = matchKey(c.id, match);
      const choice = choices.get(key);
      return {
        key,
        chapterId: c.id,
        match,
        ticked: choice?.ticked ?? match.ticked,
        title: choice?.title ?? match.title,
        headingEnd: choice?.headingEnd ?? match.headingEnd,
        after: choice?.after ?? match.after,
      };
    });
    let next: HeadingRow | null = null;
    for (const row of [...rows].reverse()) {
      if (next && next.match.paragraph === row.match.paragraph) {
        row.limit = next.match.offset;
        if (row.headingEnd > row.limit) {
          // The title starts where the heading does, so its first characters are what is left of the heading.
          row.title = headingTitle([...row.title].slice(0, row.limit - row.match.offset).join(''));
          row.headingEnd = row.limit;
        }
      }
      if (row.ticked) next = row;
    }
    return { chapterId: c.id, title: titles.get(c.id) ?? '', rows };
  });
}

const same = (a: string, b: string) => a.normalize('NFC').trim().toLowerCase() === b.normalize('NFC').trim().toLowerCase();

interface OpeningInput {
  book: { title: string; sourceFileName: string; language: string };
  first: ChapterStat | undefined;
  /** The heading the first Chapter opens with, or empty. */
  opens: string;
  /** Numbers of the new Chapters that come out of the first one; empty when it is not split. */
  numbers: number[];
  re: RegExp | null;
}

/**
 * What the first Chapter should become when the text before its first new Chapter stays in it: opening pages get
 * their own title and are left out of the narration. Null when the first Chapter is not split, or is a Chapter of
 * its own already.
 */
export function openingProposal({ book, first, opens, numbers, re }: OpeningInput): { title: string; excluded: boolean } | null {
  if (!first || numbers.length === 0) return null;
  const stem = book.sourceFileName.replace(/\.[^.]*$/, '');
  const borrowed = [book.title, book.sourceFileName, stem].some((name) => same(name, first.title));
  if (opens) return borrowed ? { title: opens, excluded: first.excluded } : null;
  const number = chapterNumber(first.title, re);
  const taken = number !== null && numbers.includes(number);
  if (number !== null && !taken && !borrowed) return null;
  return { title: borrowed || taken ? (book.language === 'vi' ? 'Phần mở đầu' : 'Front matter') : first.title, excluded: true };
}

/** One line of the comparison. `skip` stands for Chapters that are left out because nothing near them changes. */
export interface ResultRow {
  key: string;
  kind: 'same' | 'changed' | 'new' | 'skip';
  before: string;
  after: string;
  excluded: boolean;
  problem?: { from: number; to: number } | { repeat: number };
}

interface ResultInput {
  chapters: ChapterStat[];
  groups: HeadingGroup[];
  first: { title: string; excluded: boolean } | null;
  re: RegExp | null;
}

/** The Chapters around each change and each number that is still wrong, before and after the split, and how many
 * jumps and repeats the Book would still have. `excluded` counts the new Chapters that narration would skip. */
export function buildResult({ chapters, groups, first, re }: ResultInput): { rows: ResultRow[]; problems: number; excluded: number } {
  const added = new Map(groups.map((g) => [g.chapterId, g.rows.filter((r) => r.ticked)]));
  const all: (ResultRow & { id: string; title: string })[] = [];
  chapters.forEach((c, i) => {
    const news = added.get(c.id) ?? [];
    const own = i === 0 && first ? first : c;
    const row = (key: string, kind: ResultRow['kind'], before: string, after: string, excluded: boolean) =>
      all.push({ key, id: key, title: after, kind, before, after, excluded });
    row(c.id, news.length > 0 ? 'changed' : 'same', c.title, own.title, own.excluded);
    for (const r of news) row(r.key, 'new', '', r.title, c.excluded && !c.openingPages);
  });
  const gaps = findGaps(all, re);
  const rows: ResultRow[] = [];
  let last = -1;
  const changes = (i: number) => all[i] !== undefined && all[i].kind !== 'same';
  const wrong = (i: number) => all[i] !== undefined && gaps.before.has(all[i].id);
  all.forEach((row, i) => {
    if (!changes(i) && !changes(i - 1) && !changes(i + 1) && !wrong(i) && !wrong(i + 1)) return;
    if (i > last + 1) rows.push({ key: `skip:${i}`, kind: 'skip', before: '', after: '', excluded: false });
    last = i;
    const { key, kind, before, after, excluded } = row;
    rows.push({ key, kind, before, after, excluded, problem: gaps.before.get(row.id) });
  });
  if (rows.length > 0 && last < all.length - 1) rows.push({ key: 'skip:end', kind: 'skip', before: '', after: '', excluded: false });
  return { rows, problems: gaps.count, excluded: all.filter((r) => r.kind === 'new' && r.excluded).length };
}

/** The request that carries out what is ticked. */
export function buildSplit(groups: HeadingGroup[], first: BulkSplit['first'] | null): BulkSplit {
  const cuts = groups
    .map((g) => ({
      chapter: g.chapterId,
      cuts: g.rows.filter((r) => r.ticked).map((r) => ({ paragraph: r.match.paragraph, offset: r.match.offset, headingEnd: r.headingEnd, text: r.match.text })),
    }))
    .filter((g) => g.cuts.length > 0);
  return first ? { cuts, first } : { cuts };
}

/** A paragraph around a cut: the text before it, the words a heading can end at, and the text after those. */
export interface CutView {
  before: string;
  /** `end` is the position after the word, `space` whether one follows it. */
  words: { text: string; end: number; space: boolean }[];
  after: string;
}

const BEFORE = 240;
const CHOICES = 200;
const AFTER = 300;

/** Null when the paragraph no longer has the matched text at the cut. */
export function cutView(paragraph: string, row: HeadingRow): CutView | null {
  const chars = [...paragraph];
  const { offset, text } = row.match;
  const matched = offset + [...text].length;
  if (chars.slice(offset, matched).join('') !== text) return null;
  const limit = Math.min(row.limit ?? chars.length, chars.length);
  const words: CutView['words'] = [];
  let at = offset;
  while (at < limit && (at < Math.max(offset + CHOICES, row.headingEnd) || words.length === 0)) {
    let end = words.length === 0 ? Math.min(matched, limit) : at;
    while (end < limit && chars[end] !== ' ') end++;
    const space = chars[end] === ' ' && end < limit;
    words.push({ text: chars.slice(at, end).join(''), end, space });
    at = end;
    while (at < limit && chars[at] === ' ') at++;
  }
  const from = Math.max(0, offset - BEFORE);
  const to = Math.min(chars.length, at + AFTER);
  return {
    before: (from > 0 ? '…' : '') + chars.slice(from, offset).join(''),
    words,
    after: chars.slice(at, to).join('') + (to < chars.length ? '…' : ''),
  };
}

/** The choice that ends a heading at `end`, with the title it gives by the same rules as the server. */
export function headingUpTo(paragraph: string, offset: number, end: number): Choice {
  const chars = [...paragraph];
  return {
    headingEnd: end,
    title: offset === 0 && end >= chars.length ? shorten(paragraph) : headingTitle(chars.slice(offset, end).join('')),
    after: chars.slice(end, end + 60).join('').trim(),
  };
}

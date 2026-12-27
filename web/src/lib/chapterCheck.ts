import { choiceOf, type ChapterChoice } from './chapterChoice';
import type { BulkSplit, ChapterStat, ScanMatch, ScanResult } from '../api/books';
import { chapterNumber, findGaps } from './chapterGaps';

/** Another end of a heading, with the title it gives and the text that follows it. */
export interface HeadingEnd {
  headingEnd: number;
  title: string;
  after: string;
}

/** What the author changed about a match: whether it is used, and where its heading ends. */
export interface Choice {
  chapterId: string;
  /** The match it was made on. It is found again by its text, because an edit or a split moves it. */
  match: ScanMatch;
  ticked?: boolean;
  /** Holds only while the paragraph has the same text. */
  end?: HeadingEnd;
}

/** One heading found, as the review shows it. */
export interface HeadingRow {
  key: string;
  chapterId: string;
  match: ScanMatch;
  /** What the author changed here. */
  choice?: Choice;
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

const matchKey = (chapterId: string, m: ScanMatch) => `${chapterId}:${m.paragraph}:${m.offset}:${m.text}`;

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

const samePlace = (a: ScanMatch, b: ScanMatch) => a.hash === b.hash && a.offset === b.offset;

/** How sure it is that a choice was made on this match; 0 when nothing around the heading is the same. */
function likeness(choice: Choice, chapterId: string, m: ScanMatch): number {
  // A cut nearby shortens the text around a heading, so one may be the end or the start of the other.
  const [before, after] = [
    [choice.match.before, m.before],
    [choice.match.after, m.after],
  ];
  const near =
    (before.every(Boolean) && (before[0].endsWith(before[1]) || before[1].endsWith(before[0])) ? 2 : 0) +
    (after.every(Boolean) && (after[0].startsWith(after[1]) || after[1].startsWith(after[0])) ? 2 : 0);
  return near === 0 ? 0 : near + (samePlace(choice.match, m) ? 1 : 0) + (choice.chapterId === chapterId ? 1 : 0);
}

/** Finds the matches the choices were made on: the same heading with the same text before or after it. */
function bind(scan: ScanResult, choices: readonly Choice[]): Map<ScanMatch, Choice> {
  const bound = new Map<ScanMatch, Choice>();
  if (choices.length === 0) return bound;
  const used = new Set<Choice>();
  const place = (chapterId: string, m: ScanMatch) => `${matchKey(chapterId, m)}:${m.hash}`;
  // Most choices are where they were made, so only the others are compared one by one.
  const placed = new Map(choices.map((c) => [place(c.chapterId, c.match), c]));
  for (const chapter of scan.chapters) {
    for (const match of chapter.matches) {
      const choice = placed.get(place(chapter.id, match));
      if (!choice || likeness(choice, chapter.id, match) === 0) continue;
      used.add(choice);
      bound.set(match, choice);
    }
  }
  if (used.size === choices.length) return bound;
  const heading = (m: ScanMatch) => `${m.text}\n${m.title}`;
  const wanted = new Map<string, Choice[]>();
  for (const c of choices.filter((x) => !used.has(x))) wanted.set(heading(c.match), [...(wanted.get(heading(c.match)) ?? []), c]);
  const pairs: { choice: Choice; match: ScanMatch; score: number }[] = [];
  for (const chapter of scan.chapters) {
    for (const match of chapter.matches) {
      for (const choice of wanted.get(heading(match)) ?? []) {
        const score = likeness(choice, chapter.id, match);
        if (score > 0) pairs.push({ choice, match, score });
      }
    }
  }
  for (const { choice, match } of pairs.sort((a, b) => b.score - a.score)) {
    if (used.has(choice) || bound.has(match)) continue;
    used.add(choice);
    bound.set(match, choice);
  }
  return bound;
}

/** The choices after a change to some rows, now made on the matches as they are. */
export function choose(choices: readonly Choice[], rows: HeadingRow[], change: Pick<Choice, 'ticked' | 'end'>): Choice[] {
  const replaced = new Set(rows.map((r) => r.choice));
  return [
    ...choices.filter((c) => !replaced.has(c)),
    ...rows.map((r) => ({
      ticked: r.choice?.ticked,
      end: r.choice && samePlace(r.choice.match, r.match) ? r.choice.end : undefined,
      ...change,
      chapterId: r.chapterId,
      match: r.match,
    })),
  ];
}

/** What is left of the choices after a split: a heading the author did not want is not offered again. */
export const rejected = (choices: readonly Choice[]) => choices.filter((c) => c.ticked === false);

/** The headings found, by the Chapter that holds them, with the author's choices applied. */
export function buildGroups(scan: ScanResult, chapters: ChapterStat[], choices: readonly Choice[]): HeadingGroup[] {
  const bound = bind(scan, choices);
  const titles = new Map(chapters.map((c) => [c.id, c.title]));
  return scan.chapters.map((c) => {
    const rows = c.matches.map((match): HeadingRow => {
      const choice = bound.get(match);
      const end = choice && samePlace(choice.match, match) ? choice.end : undefined;
      return {
        key: matchKey(c.id, match),
        choice,
        chapterId: c.id,
        match,
        ticked: choice?.ticked ?? match.ticked,
        title: end?.title ?? match.title,
        headingEnd: end?.headingEnd ?? match.headingEnd,
        after: end?.after ?? match.after,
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
 * their own title and are left out. Null when the first Chapter is not split, or is a Chapter of its own
 * already.
 */
export function openingProposal({ book, first, opens, numbers, re }: OpeningInput): { title: string; leftOut: boolean } | null {
  if (!first || numbers.length === 0) return null;
  const stem = book.sourceFileName.replace(/\.[^.]*$/, '');
  const borrowed = [book.title, book.sourceFileName, stem].some((name) => same(name, first.title));
  if (opens) return borrowed ? { title: opens, leftOut: choiceOf(first) === 'leaveOut' } : null;
  const number = chapterNumber(first.title, re);
  const taken = number !== null && numbers.includes(number);
  if (number !== null && !taken && !borrowed) return null;
  return { title: borrowed || taken ? (book.language === 'vi' ? 'Phần mở đầu' : 'Front matter') : first.title, leftOut: choiceOf(first) !== 'text' };
}

/** One line of the comparison. `skip` stands for Chapters that are left out because nothing near them changes. */
export interface ResultRow {
  key: string;
  kind: 'same' | 'changed' | 'new' | 'skip';
  before: string;
  after: string;
  choice: ChapterChoice;
  problem?: { from: number; to: number } | { repeat: number };
}

interface ResultInput {
  chapters: ChapterStat[];
  groups: HeadingGroup[];
  first: { title: string; choice: ChapterChoice } | null;
  re: RegExp | null;
}

/** The Chapters around each change and each number that is still wrong, before and after the split, and how many
 * jumps and repeats the Book would still have. `skipped` counts the new Chapters that narration would skip. */
export function buildResult({ chapters, groups, first, re }: ResultInput): { rows: ResultRow[]; problems: number; skipped: number } {
  const added = new Map(groups.map((g) => [g.chapterId, g.rows.filter((r) => r.ticked)]));
  const all: (ResultRow & { id: string; title: string })[] = [];
  chapters.forEach((c, i) => {
    const news = added.get(c.id) ?? [];
    const own = i === 0 && first ? first : { title: c.title, choice: choiceOf(c) };
    const row = (key: string, kind: ResultRow['kind'], before: string, after: string, choice: ChapterChoice) =>
      all.push({ key, id: key, title: after, kind, before, after, choice });
    row(c.id, news.length > 0 ? 'changed' : 'same', c.title, own.title, own.choice);
    for (const r of news) row(r.key, 'new', '', r.title, c.openingPages ? 'narrate' : choiceOf(c));
  });
  const gaps = findGaps(all, re);
  const rows: ResultRow[] = [];
  let last = -1;
  const changes = (i: number) => all[i] !== undefined && all[i].kind !== 'same';
  const wrong = (i: number) => all[i] !== undefined && gaps.before.has(all[i].id);
  all.forEach((row, i) => {
    if (!changes(i) && !changes(i - 1) && !changes(i + 1) && !wrong(i) && !wrong(i + 1)) return;
    if (i > last + 1) rows.push({ key: `skip:${i}`, kind: 'skip', before: '', after: '', choice: 'narrate' });
    last = i;
    const { key, kind, before, after, choice } = row;
    rows.push({ key, kind, before, after, choice, problem: gaps.before.get(row.id) });
  });
  if (rows.length > 0 && last < all.length - 1) rows.push({ key: 'skip:end', kind: 'skip', before: '', after: '', choice: 'narrate' });
  return { rows, problems: gaps.count, skipped: all.filter((r) => r.kind === 'new' && r.choice !== 'narrate').length };
}

/** The request that carries out what is ticked. */
export function buildSplit(groups: HeadingGroup[], first: BulkSplit['first'] | null): BulkSplit {
  const cuts = groups
    .map((g) => ({
      chapter: g.chapterId,
      cuts: g.rows.filter((r) => r.ticked).map((r) => ({ paragraph: r.match.paragraph, offset: r.match.offset, headingEnd: r.headingEnd, text: r.match.text, hash: r.match.hash })),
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

/** A heading that ends at `end`, with the title it gives by the same rules as the server. */
export function headingUpTo(paragraph: string, offset: number, end: number): HeadingEnd {
  const chars = [...paragraph];
  return {
    headingEnd: end,
    title: offset === 0 && end >= chars.length ? shorten(paragraph) : headingTitle(chars.slice(offset, end).join('')),
    after: chars.slice(end, end + 60).join('').trim(),
  };
}

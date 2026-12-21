import type { ChapterStat } from '../api/books';

/** Reads "Chương 12" or "Chapter 12" at the start of a title. */
export const DEFAULT_NUMBER_PATTERN = '^(?:Chương|Chapter)\\s+(\\d+)';

/** Compiles the numbering pattern; null when it is blank or invalid. */
export function compileNumberPattern(pattern: string): RegExp | null {
  if (!pattern) return null;
  try {
    return new RegExp(pattern, 'i');
  } catch {
    return null;
  }
}

/** The chapter number in a title: the first capture group, else the first digits of the match. */
export function chapterNumber(title: string, re: RegExp | null): number | null {
  const m = re?.exec(title);
  if (!m) return null;
  const digits = /\d+/.exec(m[1] ?? m[0])?.[0];
  if (!digits || digits.length > 9) return null;
  return Number(digits);
}

export interface Gaps {
  /** Number read from each chapter's title; chapters without one are absent. */
  numbers: Map<string, number>;
  /** Chapters that follow a jump: the numbers missing before them. */
  before: Map<string, { from: number; to: number } | { repeat: number }>;
  /** Chapters that precede a jump (they probably contain the missing chapters). */
  after: Map<string, { from: number; to: number }>;
  /** Count of jumps and repeats. */
  count: number;
}

/** Compares each numbered chapter with the previous numbered one; titles without a number are skipped. */
export function findGaps(chapters: ChapterStat[], re: RegExp | null): Gaps {
  const out: Gaps = { numbers: new Map(), before: new Map(), after: new Map(), count: 0 };
  let prev: { id: string; n: number } | null = null;
  for (const c of chapters) {
    const n = chapterNumber(c.title, re);
    if (n === null) continue;
    out.numbers.set(c.id, n);
    if (prev && n !== prev.n + 1) {
      out.count++;
      if (n > prev.n + 1) {
        const gap = { from: prev.n + 1, to: n - 1 };
        out.before.set(c.id, gap);
        out.after.set(prev.id, gap);
      } else {
        out.before.set(c.id, { repeat: n });
      }
    }
    prev = { id: c.id, n };
  }
  return out;
}

export interface ScanMatch {
  paragraph: number;
  number: number;
  text: string;
}

export interface PreviewItem {
  id: string;
  title: string;
  /** Paragraph indexes to start new chapters at. */
  cuts: number[];
  /** Numbers the chapter and its new parts will have, in order. */
  numbers: number[];
  /** Empty when the numbers fill the gap exactly; otherwise what is still wrong. */
  problem: string;
}

/**
 * For every chapter that precedes a jump and has headings inside, lists the cuts and checks that the
 * numbers they give would fill the jump exactly.
 */
export function buildPreview(chapters: ChapterStat[], gaps: Gaps, scan: Map<string, ScanMatch[]>): PreviewItem[] {
  const items: PreviewItem[] = [];
  for (const c of chapters) {
    const gap = gaps.after.get(c.id);
    const matches = scan.get(c.id);
    if (!gap || !matches?.length) continue;
    const start = gaps.numbers.get(c.id) ?? 0;
    const numbers = [start, ...matches.map((m) => m.number)];
    let problem = '';
    for (let i = 1; i < numbers.length && !problem; i++) {
      if (numbers[i] === 0) problem = 'no-number';
      else if (numbers[i] !== numbers[i - 1] + 1) problem = 'sequence';
    }
    if (!problem && numbers[numbers.length - 1] !== gap.to) problem = 'still-missing';
    items.push({ id: c.id, title: c.title, cuts: matches.map((m) => m.paragraph), numbers, problem });
  }
  return items;
}

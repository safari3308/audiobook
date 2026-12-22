/**
 * Reads "Chương 12", "Chapter 12" or "Hồi 12:" at the start of a title. "Hồi 12 tuổi" means "at the age of 12", so Hồi
 * needs punctuation or the end of the text after its number, and "\\B" keeps out "Hồi 8:30" and "Hồi 10-12".
 */
export const DEFAULT_NUMBER_PATTERN = '^(?:(?:Chương|Chapter)\\s+(\\d+)|Hồi\\s+(\\d+)\\s*(?:[:.\\-–—]\\B|$))';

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
export function findGaps(chapters: { id: string; title: string }[], re: RegExp | null): Gaps {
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

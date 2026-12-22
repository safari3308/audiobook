// Formatting kept beside the plain text (ADR-0009). Positions count code points, not the UTF-16 units of a
// JavaScript string. The rules are those of internal/text/marks.go: both must give the same normal form.

export interface Mark {
  t: 'b' | 'i' | 'br';
  s: number;
  /** A line break has no end: it stands at the space at `s`, or after a Sentence when `s` is its length. */
  e?: number;
}

export const BOLD = 1;
export const ITALIC = 2;
export const BREAK = 4;

const RUNS = [
  ['b', BOLD],
  ['i', ITALIC],
] as const;

/** The formats of each of `n` code points; the extra last place holds a line break after the text. */
export function flagsOf(n: number, marks: readonly Mark[]): number[] {
  const out = new Array<number>(n + 1).fill(0);
  for (const m of marks) {
    // A file may hold anything: what does not fit the text is ignored, as the server ignores it.
    if (!Number.isInteger(m.s) || !Number.isInteger(m.e ?? 0)) continue;
    if (m.t === 'br') {
      if (m.s >= 0 && m.s <= n && !m.e) out[m.s] |= BREAK;
      continue;
    }
    const e = m.e ?? 0;
    if ((m.t !== 'b' && m.t !== 'i') || m.s < 0 || m.s >= e || e > n) continue;
    for (let i = m.s; i < e; i++) out[i] |= m.t === 'b' ? BOLD : ITALIC;
  }
  return out;
}

/**
 * The one normal form: formatting never starts or ends on a space, and runs with only spaces between them are one
 * run. `endBreak` allows a line break after the text, as a Sentence may have.
 */
export function marksOf(points: readonly string[], flags: readonly number[], endBreak: boolean): Mark[] {
  const out: Mark[] = [];
  for (const [t, flag] of RUNS) {
    let start = -1;
    let end = -1;
    let onlySpaces = true;
    for (let i = 0; i < points.length; i++) {
      if (points[i] === ' ') continue;
      if (!(flags[i] & flag)) {
        onlySpaces = false;
        continue;
      }
      if (start >= 0 && !onlySpaces) {
        out.push({ t, s: start, e: end });
        start = -1;
      }
      if (start < 0) start = i;
      end = i + 1;
      onlySpaces = true;
    }
    if (start >= 0) out.push({ t, s: start, e: end });
  }
  for (let i = 0; i <= points.length; i++) {
    if (flags[i] & BREAK && (points[i] === ' ' || (i === points.length && endBreak))) out.push({ t: 'br', s: i });
  }
  return out.sort((a, b) => a.s - b.s || (a.t < b.t ? -1 : a.t > b.t ? 1 : 0));
}

/** The marks of a paragraph in the normal form. */
export function normalize(text: string, marks: readonly Mark[]): Mark[] {
  if (marks.length === 0) return [];
  const points = Array.from(text);
  return marksOf(points, flagsOf(points.length, marks), false);
}

/** The text and marks of a paragraph from those of its Sentences. */
export function joinSentences(sentences: readonly { text: string; marks?: Mark[] }[]): { text: string; marks: Mark[] } {
  const text = sentences.map((s) => s.text).join(' ');
  if (!sentences.some((s) => s.marks?.length)) return { text, marks: [] };
  const all: Mark[] = [];
  let at = 0;
  for (const s of sentences) {
    const points = Array.from(s.text);
    // Each Sentence by itself first: a mark beyond its end must not move into the next one.
    const own = marksOf(points, flagsOf(points.length, s.marks ?? []), true);
    for (const m of own) all.push(m.t === 'br' ? { t: m.t, s: m.s + at } : { t: m.t, s: m.s + at, e: (m.e ?? 0) + at });
    at += points.length + 1;
  }
  return { text, marks: normalize(text, all) };
}

// A code point that composes with the one before it: combining marks, and the vowels and finals of Hangul.
const COMPOSES = new RegExp('^(?:\\p{M}|[\\u1160-\\u11ff])$', 'u');
const REMOVED = /^(?:\u00ad|\u200b|\u200c|\u200d|\u2060|\ufeff)$/;
const SPACE = /^[\u00a0\u2007\u202f\u2009\u200a\u2002\u2003\n\r]$/;
// eslint-disable-next-line no-control-regex
const CONTROL = /^[\u0000-\u001f\u007f-\u009f]$/;

/** `clean` for a text with formatting: the same text, with the marks moved along with what they format. */
export function cleanMarked(text: string, marks: readonly Mark[]): { text: string; marks: Mark[] } {
  const raw = Array.from(text);
  const in_ = flagsOf(raw.length, marks);
  let points: string[] = [];
  let flags: number[] = [];
  // NFC one segment at a time: what a segment composes to has the formats of all of it.
  for (let i = 0; i < raw.length; ) {
    let segment = raw[i];
    let flag = in_[i];
    for (i++; i < raw.length && COMPOSES.test(raw[i]); i++) {
      segment += raw[i];
      flag |= in_[i];
    }
    for (let c of segment.normalize('NFC')) {
      if (REMOVED.test(c)) continue;
      if (SPACE.test(c)) c = ' ';
      else if (CONTROL.test(c)) continue;
      points.push(c);
      flags.push(flag);
    }
  }
  // Footnote markers go with their formats.
  const footnote = (i: number) => {
    if (points[i] !== '[') return 0;
    let j = i + 1;
    while (j < i + 4 && /^[0-9]$/.test(points[j] ?? '')) j++;
    return j > i + 1 && points[j] === ']' ? j + 1 - i : 0;
  };
  const keptPoints: string[] = [];
  const keptFlags: number[] = [];
  for (let i = 0; i < points.length; i++) {
    const marker = footnote(i);
    if (marker > 0) {
      i += marker - 1;
      continue;
    }
    // A run of spaces becomes one, with the formats of all of it, so a line break in the run stays.
    if (points[i] === ' ' && keptPoints[keptPoints.length - 1] === ' ') keptFlags[keptFlags.length - 1] |= flags[i];
    else {
      keptPoints.push(points[i]);
      keptFlags.push(flags[i]);
    }
  }
  let start = 0;
  let end = keptPoints.length;
  while (start < end && /^\s$/.test(keptPoints[start])) start++;
  while (end > start && /^\s$/.test(keptPoints[end - 1])) end--;
  points = keptPoints.slice(start, end);
  flags = [...keptFlags.slice(start, end), 0];
  return { text: points.join(''), marks: marksOf(points, flags, false) };
}

/** A stretch of text with the same formats. */
export interface Piece {
  text: string;
  bold: boolean;
  italic: boolean;
  /** A line break stands here; `text` is then the space it replaces, or empty after the last word. */
  lineBreak: boolean;
}

/** A text cut into stretches of one format, with each line break on its own. */
export function pieces(text: string, marks: readonly Mark[] = []): Piece[] {
  const points = Array.from(text);
  const flags = flagsOf(points.length, marks);
  const out: Piece[] = [];
  let from = 0;
  const push = (to: number) => {
    if (to > from) out.push({ text: points.slice(from, to).join(''), bold: Boolean(flags[from] & BOLD), italic: Boolean(flags[from] & ITALIC), lineBreak: false });
    from = to;
  };
  for (let i = 0; i <= points.length; i++) {
    // A line break stands on a space or after the text; anywhere else it would take a letter's place.
    if (flags[i] & BREAK && (i === points.length || points[i] === ' ')) {
      push(i);
      out.push({ text: points[i] ?? '', bold: Boolean(flags[i] & BOLD), italic: Boolean(flags[i] & ITALIC), lineBreak: true });
      from = i + 1;
    } else if (i === points.length || (i > from && (flags[i] & 3) !== (flags[from] & 3))) push(i);
  }
  return out;
}

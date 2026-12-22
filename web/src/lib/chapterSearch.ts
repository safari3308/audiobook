import type { Paragraph } from '../api/books';

export const paragraphText = (p: Paragraph) => p.sentences.map((s) => s.text).join(' ');

export interface Search {
  re: RegExp | null;
  /** Why the pattern cannot be used; empty when it is valid or blank. */
  error: string;
}

/** Compiles a user pattern, case-insensitive. A blank pattern is no search; one matching empty text is refused. */
export function compileSearch(pattern: string): Search {
  if (pattern === '') return { re: null, error: '' };
  let re: RegExp;
  try {
    re = new RegExp(pattern, 'gi');
  } catch (err) {
    return { re: null, error: err instanceof Error ? err.message : String(err) };
  }
  if (re.test('')) return { re: null, error: 'empty' };
  re.lastIndex = 0;
  return { re, error: '' };
}

/** Indexes of the paragraphs whose text matches. */
export function findMatches(paragraphs: Paragraph[], re: RegExp | null): number[] {
  if (!re) return [];
  const out: number[] = [];
  paragraphs.forEach((p, i) => {
    re.lastIndex = 0;
    if (re.test(paragraphText(p))) out.push(i);
  });
  re.lastIndex = 0;
  return out;
}

export interface Segment {
  text: string;
  hit: boolean;
}

/** Cuts text into alternating plain and matched segments. */
export function highlight(text: string, re: RegExp | null): Segment[] {
  if (!re) return [{ text, hit: false }];
  const out: Segment[] = [];
  let last = 0;
  for (const m of text.matchAll(re)) {
    if (m[0] === '') continue;
    const at = m.index ?? 0;
    if (at > last) out.push({ text: text.slice(last, at), hit: false });
    out.push({ text: m[0], hit: true });
    last = at + m[0].length;
  }
  if (last < text.length) out.push({ text: text.slice(last), hit: false });
  return out.length ? out : [{ text, hit: false }];
}

export interface FindState {
  pattern: string;
  /** The find row is showing. */
  open: boolean;
}

const noFind: FindState = { pattern: '', open: false };
let remembered: FindState & { bookId: string } = { bookId: '', ...noFind };

/** The find row of a Book, kept in memory only so it survives moving between its Chapters. */
export const rememberedFind = (bookId: string): FindState => (remembered.bookId === bookId ? { pattern: remembered.pattern, open: remembered.open } : noFind);
export const rememberFind = (bookId: string, find: FindState) => {
  remembered = { bookId, ...find };
};

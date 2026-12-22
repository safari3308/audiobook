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
export function findMatches(texts: string[], re: RegExp | null): number[] {
  if (!re) return [];
  const out: number[] = [];
  texts.forEach((text, i) => {
    re.lastIndex = 0;
    if (re.test(text)) out.push(i);
  });
  re.lastIndex = 0;
  return out;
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

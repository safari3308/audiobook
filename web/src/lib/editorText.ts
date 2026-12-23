// Pure text rules of the Chapter editor. The editor knows blocks: text, headings, quotes and scene breaks, the
// text ones with their formatting; the server decides where Sentences end.
import type { OpenChapter, Paragraph, TextSave } from '../api/books';
import { cleanMarked, joinSentences, pieces, type Mark } from './marks';

export interface Block {
  kind: 'text' | 'heading' | 'quote' | 'break';
  /** Empty for a scene break. */
  text: string;
  /** Formatting, in code points of `text`; left out when there is none. */
  marks?: Mark[];
}

/** What the page holds: the title line, whether it is read aloud, and the text below it. */
export interface Draft {
  title: string;
  readAloud: boolean;
  paragraphs: Block[];
}

export interface DocNode {
  type: string;
  attrs?: Record<string, unknown>;
  text?: string;
  content?: DocNode[];
}

/** What the server makes of typed text (text.Clean in Go). */
export function clean(text: string): string {
  return (
    text
      .normalize('NFC')
      // Soft hyphens and zero-width characters go, odd spaces and line breaks become spaces.
      .replace(/\u00ad|\u200b|\u200c|\u200d|\u2060|\ufeff/g, '')
      .replace(/[\u00a0\u2007\u202f\u2009\u200a\u2002\u2003\n\r]/g, ' ')
      // eslint-disable-next-line no-control-regex
      .replace(/[\u0000-\u001f\u007f-\u009f]/g, '')
      .replace(/\[\d{1,3}\]/g, '')
      .replace(/ +/g, ' ')
      .trim()
  );
}

const block = (kind: Block['kind'], text: string, marks: Mark[]): Block => (marks.length > 0 ? { kind, text, marks } : { kind, text });

export function blockOf(p: Paragraph): Block {
  const { text, marks } = joinSentences(p.sentences);
  return block(p.kind, text, marks);
}

export function draftOf(chapter: Pick<OpenChapter, 'title' | 'headingTitle' | 'paragraphs'>): Draft {
  const blocks = chapter.paragraphs.map(blockOf);
  if (chapter.headingTitle) return { title: blocks[0].text, readAloud: true, paragraphs: blocks.slice(1) };
  return { title: chapter.title, readAloud: false, paragraphs: blocks };
}

const NODES = { text: 'paragraph', heading: 'heading', quote: 'blockquote', break: 'horizontalRule' } as const;

/** The text of a block with its formatting, as the editor's nodes. */
function inline(b: Block): DocNode[] {
  if (!b.marks) return b.text ? [{ type: 'text', text: b.text }] : [];
  return pieces(b.text, b.marks).map((p) => {
    if (p.lineBreak) return { type: 'hardBreak' };
    const marks = [...(p.bold ? [{ type: 'bold' }] : []), ...(p.italic ? [{ type: 'italic' }] : [])];
    return { type: 'text', text: p.text, ...(marks.length > 0 ? { marks } : {}) };
  });
}

/** The editor's document. It always has a block to type in. */
export function docOf(blocks: Block[]): DocNode {
  const list: Block[] = blocks.length > 0 ? blocks : [{ kind: 'text', text: '' }];
  return {
    type: 'doc',
    content: list.map((b) => {
      const content = b.kind === 'break' ? [] : inline(b);
      return { type: NODES[b.kind], ...(b.kind === 'heading' ? { attrs: { level: 2 } } : {}), ...(content.length > 0 ? { content } : {}) };
    }),
  };
}

/** The paragraphs that are saved: an empty block is only room to type in, a scene break is kept. */
export const filled = (blocks: Block[]) => blocks.filter((b) => b.kind === 'break' || clean(b.text) !== '');

/**
 * `clean`, remembered. Every key compares the whole Chapter with the saved text, and all but the paragraph typed
 * in is as it was: cleaning a long Chapter again each time takes longer than the rest of the key.
 */
const known = new Map<string, string>();
function cleanedOnce(text: string) {
  let out = known.get(text);
  if (out === undefined) {
    if (known.size >= 20_000) known.clear();
    known.set(text, (out = clean(text)));
  }
  return out;
}

const formatted = new WeakMap<Block, [string, string, Mark[]?]>();

/** A block as the server would keep it: its kind, its cleaned text and, if there is any, its formatting. */
function entryOf(b: Block): [string, string, Mark[]?] {
  // A heading holds no formatting.
  if (!b.marks || b.kind === 'heading') return [b.kind, cleanedOnce(b.text)];
  let out = formatted.get(b);
  if (!out) {
    const made = cleanMarked(b.text, b.marks);
    formatted.set(b, (out = made.marks.length > 0 ? [b.kind, made.text, made.marks] : [b.kind, made.text]));
  }
  return out;
}

/** Two drafts with the same key save the same Chapter. */
export const draftKey = (d: Draft) =>
  JSON.stringify([d.title.trim(), d.readAloud, d.paragraphs.map(entryOf).filter(([kind, text]) => text !== '' || kind === 'break')]);

/** Whether there is anything to read; scene breaks alone are nothing. */
export const hasText = (d: Draft) => d.readAloud || d.paragraphs.some((b) => clean(b.text) !== '');

/** A draft as it is saved and compared: an empty title is not saved, `lastTitle` stays. */
export const titled = (d: Draft, lastTitle: string): Draft => (d.title.trim() === '' ? { ...d, title: lastTitle } : d);

/** The request that saves a draft. */
export function payloadOf(d: Draft, base: string, lastTitle: string, keep = false): TextSave {
  return {
    base,
    title: titled(d, lastTitle).title,
    readAloud: d.readAloud,
    paragraphs: filled(d.paragraphs),
    // Says that this page knows formatting; the server refuses a save that could lose it unknowingly.
    formatted: true,
    keep,
  };
}

/** Whether the server holds what this save asked for, although its answer never arrived. */
export function savedAs(save: TextSave, chapter: OpenChapter): boolean {
  const there = draftOf(chapter);
  if (there.readAloud !== save.readAloud) return false;
  const titles = save.readAloud ? clean(there.title) === clean(save.title) : there.title.trim() === save.title.trim();
  const blocks = filled(save.paragraphs);
  return titles && there.paragraphs.length === blocks.length && blocks.every((b, i) => JSON.stringify(entryOf(b)) === JSON.stringify(entryOf(there.paragraphs[i])));
}

/** The index a block of the editor has among the saved paragraphs, counting the read-aloud title. */
export const savedIndex = (blocks: Block[], index: number, readAloud: boolean) => filled(blocks.slice(0, index)).length + (readAloud ? 1 : 0);

/**
 * Pasted plain text as paragraphs: blank lines separate them; without any blank line, every line is one.
 */
export function pasteParagraphs(text: string): string[] {
  const lines = text.replace(/\r\n?/g, '\n').replace(/\u2028|\u2029/g, '\n');
  const parts = /\n[^\S\n]*\n/.test(lines) ? lines.split(/\n[^\S\n]*\n/).map((p) => p.replace(/[^\S\n]*\n[^\S\n]*/g, ' ')) : lines.split('\n');
  return parts.map((p) => p.replace(/\t/g, ' ').trim()).filter((p) => p !== '');
}

const TABLE_LIMIT = 4_000_000;

/** Which paragraphs of an older text are not in the present one, by the longest common order. */
export function changedParagraphs(old: Block[], present: Block[]): boolean[] {
  const key = (b: Block) => `${b.kind}\n${b.text}${b.marks ? `\n${JSON.stringify(b.marks)}` : ''}`;
  const all = old.map(key);
  const now = present.map(key);
  // Most of a text is as it was: only the part between the unchanged start and end is compared, which keeps the
  // table small in a long Chapter.
  let head = 0;
  while (head < all.length && head < now.length && all[head] === now[head]) head++;
  let tail = 0;
  while (tail < all.length - head && tail < now.length - head && all[all.length - 1 - tail] === now[now.length - 1 - tail]) tail++;
  const a = all.slice(head, all.length - tail);
  const b = now.slice(head, now.length - tail);
  // Two long texts that differ from end to end would need a table of gigabytes: there a paragraph counts as
  // unchanged when the present text has it anywhere.
  if (a.length * b.length > TABLE_LIMIT) {
    const left = new Map<string, number>();
    for (const text of b) left.set(text, (left.get(text) ?? 0) + 1);
    const changed = a.map((text) => {
      const n = left.get(text) ?? 0;
      left.set(text, n - 1);
      return n <= 0;
    });
    return [...all.slice(0, head).map(() => false), ...changed, ...all.slice(all.length - tail).map(() => false)];
  }
  const rows = Array.from({ length: a.length + 1 }, () => new Uint32Array(b.length + 1));
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) rows[i][j] = a[i] === b[j] ? rows[i + 1][j + 1] + 1 : Math.max(rows[i + 1][j], rows[i][j + 1]);
  }
  const changed = a.map(() => true);
  for (let i = 0, j = 0; i < a.length && j < b.length; ) {
    if (a[i] === b[j]) {
      changed[i] = false;
      i++;
      j++;
    } else if (rows[i + 1][j] >= rows[i][j + 1]) i++;
    else j++;
  }
  return [...all.slice(0, head).map(() => false), ...changed, ...all.slice(all.length - tail).map(() => false)];
}

// Formatting in the editor: the nodes and marks, the keys, what typing and pasting make of them.
import { Extension, type Editor } from '@tiptap/core';
import { Blockquote } from '@tiptap/extension-blockquote';
import { Bold } from '@tiptap/extension-bold';
import { HardBreak } from '@tiptap/extension-hard-break';
import { Heading } from '@tiptap/extension-heading';
import { HorizontalRule } from '@tiptap/extension-horizontal-rule';
import { Italic } from '@tiptap/extension-italic';
import { Fragment, Slice, type Node as ProseNode, type Schema } from '@tiptap/pm/model';
import { closeHistory } from '@tiptap/pm/history';
import { Plugin, TextSelection, type Transaction } from '@tiptap/pm/state';
import type { EditorView } from '@tiptap/pm/view';
import type { Block } from '../../lib/editorText';

/** A quote is a paragraph of its own kind, not a box around paragraphs: every block of the page is a paragraph. */
const Quote = Blockquote.extend({ content: 'inline*', addKeyboardShortcuts: () => ({}), addInputRules: () => [] });

/** A heading holds plain text. */
const PlainHeading = Heading.extend({ marks: '' }).configure({ levels: [2] });

const AllItalic = Italic.extend({
  parseHTML() {
    return [...(this.parent?.() ?? []), { tag: 'cite' }, { tag: 'dfn' }, { tag: 'var' }];
  },
});

/** A line break shows in a paragraph or a quote only; in a heading it is a space. */
function noBreaksInHeadings(tr: Transaction) {
  const at: number[] = [];
  tr.doc.forEach((block, offset) => {
    if (block.type.name !== 'heading') return;
    block.forEach((child, inner) => {
      if (child.type.name === 'hardBreak') at.push(offset + 1 + inner);
    });
  });
  for (const pos of at) tr.replaceWith(pos, pos + 1, tr.doc.type.schema.text(' '));
  return at.length > 0 ? tr : null;
}

/** Turns the textblocks between two positions into one kind. A heading loses its formatting. */
export function setKind(editor: Editor, from: number, to: number, kind: Exclude<Block['kind'], 'break'>) {
  // A command dispatched by hand is not stopped by the editor being read-only.
  if (!editor.isEditable) return;
  const { heading, paragraph, blockquote } = editor.schema.nodes;
  const type = kind === 'heading' ? heading : kind === 'quote' ? blockquote : paragraph;
  const tr = editor.state.tr.setBlockType(from, to, type, kind === 'heading' ? { level: 2 } : undefined);
  noBreaksInHeadings(tr);
  editor.view.dispatch(tr);
}

/**
 * Puts a scene break after block `index`, or in its place when it is empty, and the cursor in the paragraph after
 * it, which is made when there is none.
 */
export function insertSceneBreak(editor: Editor, index: number) {
  const { state } = editor;
  if (!editor.isEditable || index >= state.doc.childCount) return;
  let from = 0;
  for (let i = 0; i < index; i++) from += state.doc.child(i).nodeSize;
  const block = state.doc.child(index);
  const { horizontalRule, paragraph } = state.schema.nodes;
  const empty = block.isTextblock && block.content.size === 0;
  const tr = state.tr;
  const at = empty ? from : from + block.nodeSize;
  if (empty) tr.replaceWith(from, from + block.nodeSize, horizontalRule.create());
  else tr.insert(at, horizontalRule.create());
  const after = at + 1;
  if (!tr.doc.nodeAt(after)?.isTextblock) tr.insert(after, paragraph.create());
  tr.setSelection(TextSelection.create(tr.doc, after + 1));
  editor.view.dispatch(tr.scrollIntoView());
}

function enter(editor: Editor) {
  const { state } = editor;
  const { $from, empty } = state.selection;
  if ($from.parent.type.name !== 'blockquote') return false;
  // Enter in an empty quote line leaves the quote.
  if (empty && $from.parent.content.size === 0) {
    setKind(editor, $from.pos, $from.pos, 'text');
    return true;
  }
  // Bold or italic that is on stays on in the new line, as after Enter in a paragraph.
  const marks = state.storedMarks || ($from.parentOffset > 0 ? $from.marks() : null);
  const tr = state.tr.deleteSelection();
  tr.split(tr.selection.from, 1, [{ type: state.schema.nodes.blockquote }]);
  if (marks) tr.ensureMarks(marks);
  editor.view.dispatch(tr.scrollIntoView());
  return true;
}

// An opening mark stands at the start or after a space or an opening quotation mark, and the words it formats
// start and end with something else than a space.
const TYPED = [
  { re: /(^|[\s([{“"'‘«])\*\*([^*\s](?:[^*]*[^*\s])?)\*\*$/, mark: 'bold', length: 2 },
  { re: /(^|[\s([{“"'‘«])\*([^*\s](?:[^*]*[^*\s])?)\*$/, mark: 'italic', length: 1 },
];

/**
 * `**bold**`, `*italic*`, `> ` at the start of a paragraph and `---` alone in one format as the last character is
 * typed. The character is typed first and the formatting is a step of its own, so one Undo gives the typed
 * characters back. Nothing happens while an input method is composing.
 */
function typed(editor: Editor, view: EditorView, from: number, to: number, input: string) {
  if (view.composing || !editor.isEditable) return false;
  const $from = view.state.doc.resolve(from);
  const block = $from.parent;
  if (block.type.name !== 'paragraph' && block.type.name !== 'blockquote') return false;
  const before = block.textBetween(0, $from.parentOffset, undefined, ' ') + input;
  const start = $from.start();
  const end = from + input.length;
  const atEnd = view.state.doc.resolve(to).parentOffset === block.content.size;
  let apply: (() => void) | null = null;
  if (before === '> ' && block.type.name === 'paragraph') {
    apply = () => {
      const tr = closeHistory(view.state.tr).delete(start, start + 2);
      view.dispatch(tr.setBlockType(start, start, view.state.schema.nodes.blockquote));
    };
  } else if (before === '---' && atEnd && block.type.name === 'paragraph') {
    apply = () => {
      view.dispatch(closeHistory(view.state.tr).delete(start, start + 3));
      insertSceneBreak(editor, view.state.selection.$from.index(0));
    };
  } else {
    const found = TYPED.map((t) => ({ ...t, m: t.re.exec(before) })).find((t) => t.m);
    if (found?.m) {
      const [whole, lead] = found.m;
      const open = start + found.m.index + lead.length;
      const length = whole.length - lead.length;
      apply = () => {
        const tr = closeHistory(view.state.tr);
        tr.delete(end - found.length, end).delete(open, open + found.length);
        const mark = view.state.schema.marks[found.mark];
        tr.addMark(open, open + length - 2 * found.length, mark.create()).removeStoredMark(mark);
        view.dispatch(tr);
      };
    }
  }
  if (!apply) return false;
  view.dispatch(view.state.tr.insertText(input, from, to));
  apply();
  // What is typed next is not undone together with the formatting.
  view.dispatch(closeHistory(view.state.tr));
  return true;
}

const BLOCKS = 'p, div, li, ul, ol, table, h1, h2, h3, h4, h5, h6, blockquote, hr';

/**
 * The content of a quote as quoted paragraphs: each block of it, and each stretch of text between blocks.
 * Headings and scene breaks stay what they are.
 */
function quoteLines(doc: Document, parent: Element): Node[] {
  const out: Node[] = [];
  let run: HTMLElement | null = null;
  for (const child of Array.from(parent.childNodes)) {
    const el = child instanceof Element ? child : null;
    if (el && (el.matches(BLOCKS) || el.querySelector(BLOCKS))) {
      run = null;
      if (/^(H[1-6]|HR)$/.test(el.tagName)) out.push(el);
      else if (el.querySelector(BLOCKS)) out.push(...quoteLines(doc, el));
      else {
        const line = doc.createElement('blockquote');
        line.append(...Array.from(el.childNodes));
        out.push(line);
      }
    } else if (run || (child.textContent ?? '').trim() !== '') {
      if (!run) out.push((run = doc.createElement('blockquote')));
      run.append(child);
    }
  }
  return out;
}

/** The elements whose line ends are part of their text. */
const PREFORMATTED = 'pre, [style*="white-space"]';

/**
 * Preformatted text as plain pasting reads it: a blank line ends a paragraph, a single line end is a space. A text
 * file opened in a browser is one such block.
 */
function unwrapPreformatted(doc: Document) {
  for (const el of Array.from(doc.querySelectorAll<HTMLElement>(PREFORMATTED))) {
    if (el.tagName !== 'PRE' && !el.style.whiteSpace.startsWith('pre')) continue;
    const walker = doc.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    const texts: Text[] = [];
    while (walker.nextNode()) texts.push(walker.currentNode as Text);
    for (const node of texts) {
      const lines = node.data.split(/\r\n?|\n/);
      if (lines.length === 1) continue;
      node.replaceWith(
        ...lines.flatMap((line, i) => {
          if (i === 0) return [line];
          const end = doc.createElement('br');
          end.dataset.lineEnd = '';
          return [end, line];
        })
      );
    }
    el.style.removeProperty('white-space');
  }
  // In reading order, across elements: line ends with nothing but spaces between them make a blank line.
  const walker = doc.createTreeWalker(doc.body, NodeFilter.SHOW_TEXT | NodeFilter.SHOW_ELEMENT);
  let run: Element[] = [];
  const single: Element[] = [];
  const close = () => {
    if (run.length === 1 && run[0].hasAttribute('data-line-end')) single.push(run[0]);
    run = [];
  };
  while (walker.nextNode()) {
    const node = walker.currentNode;
    if (node instanceof Element) {
      if (node.tagName === 'BR') run.push(node);
    } else if (node.textContent!.trim() !== '') close();
  }
  close();
  for (const br of single) br.replaceWith(' ');
  for (const pre of Array.from(doc.querySelectorAll('pre'))) {
    const p = doc.createElement('p');
    p.append(...Array.from(pre.childNodes));
    pre.replaceWith(p);
  }
}

/** The runs of inline content that two or more line breaks in a row separate. */
function paragraphsIn(content: Fragment): Fragment[] {
  const out: ProseNode[][] = [[]];
  let gap: ProseNode[] = [];
  let breaks = 0;
  content.forEach((node) => {
    const isBreak = node.type.name === 'hardBreak';
    if (isBreak || (breaks > 0 && node.isText && node.text!.trim() === '')) {
      gap.push(node);
      if (isBreak) breaks++;
      return;
    }
    if (breaks > 1) out.push([]);
    else out[out.length - 1].push(...gap);
    out[out.length - 1].push(node);
    gap = [];
    breaks = 0;
  });
  if (breaks === 1) out[out.length - 1].push(...gap);
  const parts = out.filter((part) => part.length > 0);
  return (parts.length > 0 ? parts : [[]]).map((part) => Fragment.from(part));
}

function splitBlocks(content: Fragment): Fragment {
  const out: ProseNode[] = [];
  content.forEach((node) => {
    if (node.isTextblock) out.push(...paragraphsIn(node.content).map((part) => node.copy(part)));
    else out.push(node.copy(splitBlocks(node.content)));
  });
  return Fragment.from(out);
}

/** Pasted text with two line breaks in a row is two paragraphs: a paragraph never holds a blank line. */
export function splitAtBlankLines(slice: Slice, schema: Schema): Slice {
  if (!slice.content.firstChild?.isInline) return new Slice(splitBlocks(slice.content), slice.openStart, slice.openEnd);
  const parts = paragraphsIn(slice.content);
  if (parts.length === 1) return slice;
  return new Slice(Fragment.from(parts.map((part) => schema.nodes.paragraph.create(null, part))), 1, 1);
}

/**
 * Pasted HTML before the schema reads it: a quote around paragraphs becomes quoted paragraphs, every heading is
 * the page's heading, and table rows stay apart. The schema then keeps only what a Chapter supports.
 */
export function preparePasted(html: string): string {
  // A document of its own: nothing in it runs or loads.
  const doc = new DOMParser().parseFromString(html, 'text/html');
  unwrapPreformatted(doc);
  for (const cell of Array.from(doc.querySelectorAll('td, th'))) cell.append(' ');
  for (const row of Array.from(doc.querySelectorAll('tr'))) {
    const line = doc.createElement('p');
    line.append(...Array.from(row.querySelectorAll('td, th')).flatMap((cell) => Array.from(cell.childNodes)));
    row.closest('table')?.before(line);
    row.remove();
  }
  // Only the outermost: nested quotes end up as one level.
  for (const quote of Array.from(doc.querySelectorAll('blockquote'))) {
    if (!doc.body.contains(quote) || quote.parentElement?.closest('blockquote') || !quote.querySelector(BLOCKS)) continue;
    quote.replaceWith(...quoteLines(doc, quote));
  }
  for (const h of Array.from(doc.querySelectorAll('h1, h3, h4, h5, h6'))) {
    const heading = doc.createElement('h2');
    heading.append(...Array.from(h.childNodes));
    h.replaceWith(heading);
  }
  return doc.body.innerHTML;
}

const FormattingRules = Extension.create({
  name: 'formattingRules',
  addKeyboardShortcuts() {
    return {
      Enter: () => enter(this.editor),
      'Shift-Enter': () => {
        const { selection } = this.editor.state;
        const name = selection.$from.parent.type.name;
        // A heading holds one line: there the key starts a new paragraph.
        if (name !== 'paragraph' && name !== 'blockquote') return this.editor.commands.splitBlock();
        const node = this.editor.schema.nodes.hardBreak.create();
        this.editor.view.dispatch(this.editor.state.tr.replaceSelectionWith(node).scrollIntoView());
        return true;
      },
    };
  },
  addProseMirrorPlugins() {
    const editor = this.editor;
    return [
      new Plugin({
        // A read-only page stays as it is, whatever asks for the change. Words an input method was still composing
        // are already on the screen, so they are taken: the page must hold what it shows.
        filterTransaction: (tr) => !tr.docChanged || editor.isEditable || tr.getMeta('composition') !== undefined,
        appendTransaction: (trs, _old, state) => (trs.some((tr) => tr.docChanged) ? noBreaksInHeadings(state.tr) : null),
        props: { handleTextInput: (view, from, to, input) => typed(editor, view, from, to, input) },
      }),
    ];
  },
});

export const formatting = [PlainHeading, Quote, HorizontalRule.extend({ addInputRules: () => [] }), HardBreak.extend({ addKeyboardShortcuts: () => ({}) }), Bold, AllItalic, FormattingRules];

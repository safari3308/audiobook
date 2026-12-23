// The editor's nodes as blocks of text with formatting.
import type { Node } from '@tiptap/pm/model';
import type { Block } from '../../lib/editorText';
import { normalize, type Mark } from '../../lib/marks';

const KINDS: Record<string, Block['kind']> = { paragraph: 'text', heading: 'heading', blockquote: 'quote', horizontalRule: 'break' };

/** A block's text with a space for a line break: its offsets are those of the positions in the block. */
export const textOf = (node: Node) => node.textBetween(0, node.content.size, undefined, ' ');

// A key redraws one node; every other block of a long Chapter is as it was.
const made = new WeakMap<Node, Block>();

export function blockOfNode(node: Node): Block {
  let out = made.get(node);
  if (out) return out;
  let text = '';
  let at = 0;
  const marks: Mark[] = [];
  node.forEach((child) => {
    if (!child.isText) {
      marks.push({ t: 'br', s: at });
      text += ' ';
      at += 1;
      return;
    }
    const piece = child.text ?? '';
    // Positions of marks count code points.
    const length = Array.from(piece).length;
    for (const mark of child.marks) marks.push({ t: mark.type.name === 'bold' ? 'b' : 'i', s: at, e: at + length });
    text += piece;
    at += length;
  });
  const kind = KINDS[node.type.name] ?? 'text';
  const clean = marks.length > 0 ? normalize(text, marks) : marks;
  out = clean.length > 0 ? { kind, text, marks: clean } : { kind, text };
  made.set(node, out);
  return out;
}

export function blocksOf(doc: Node): Block[] {
  const out: Block[] = [];
  doc.forEach((node) => out.push(blockOfNode(node)));
  return out;
}

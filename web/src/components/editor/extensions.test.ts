import { afterEach, expect, it } from 'vitest';
import { Editor } from '@tiptap/core';
import { Document } from '@tiptap/extension-document';
import { Paragraph } from '@tiptap/extension-paragraph';
import { Text } from '@tiptap/extension-text';
import { Find, findKey } from './extensions';

let editor: Editor;
afterEach(() => editor.destroy());

const make = (...texts: string[]) =>
  new Editor({ extensions: [Document, Paragraph, Text, Find], content: { type: 'doc', content: texts.map((text) => ({ type: 'paragraph', content: text ? [{ type: 'text', text }] : [] })) } });
const marks = () => findKey.getState(editor.state)!.set.find().map((d) => `${d.from}-${d.to}`);
const search = (re: RegExp | null) => editor.view.dispatch(editor.state.tr.setMeta(findKey, { re, active: null }));
/** What searching the whole text afresh marks. */
const afresh = () => {
  const out: string[] = [];
  editor.state.doc.forEach((block, offset) => {
    for (const m of block.textContent.matchAll(/a+/g)) out.push(`${offset + 1 + m.index}-${offset + 1 + m.index + m[0].length}`);
  });
  return out;
};

it('keeps the marks right through every change, searching only the blocks that changed', () => {
  editor = make('a bab', 'aa', '', 'xaax', 'a');
  const re = /a+/g;
  search(re);
  let seed = 7;
  const next = (n: number) => (seed = (seed * 48271) % 0x7fffffff) % n;
  for (let step = 0; step < 300; step++) {
    const size = editor.state.doc.content.size;
    const pos = 1 + next(Math.max(1, size - 1));
    const op = next(5);
    if (op === 0) editor.commands.insertContentAt(pos, 'a');
    else if (op === 1) editor.commands.insertContentAt(pos, 'b');
    else if (op === 2) editor.chain().setTextSelection(pos).splitBlock().run();
    else if (op === 3) editor.commands.deleteRange({ from: pos, to: Math.min(size, pos + 1 + next(8)) });
    else editor.chain().setTextSelection(pos).joinBackward().run();
    expect([step, marks()]).toEqual([step, afresh()]);
  }
});

it('does not search the other blocks again after a key', () => {
  editor = make(...Array.from({ length: 200 }, (_, i) => `đoạn ${i} a`));
  const re = /a+/g;
  search(re);
  let searched = 0;
  const matchAll = String.prototype.matchAll;
  String.prototype.matchAll = function (this: string, r: RegExp) {
    searched++;
    return matchAll.call(this, r);
  };
  editor.commands.insertContentAt(5, 'x');
  String.prototype.matchAll = matchAll;
  expect(searched).toBe(1);
});

it('says on the editor that words are marked, only while they are', () => {
  editor = make('aa');
  search(/a/g);
  expect(editor.view.dom.classList.contains('finding')).toBe(true);
  search(null);
  expect(editor.view.dom.classList.contains('finding')).toBe(false);
});

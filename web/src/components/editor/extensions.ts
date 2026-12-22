import { Extension, type Editor } from '@tiptap/core';
import { Fragment, Slice, type Node } from '@tiptap/pm/model';
import { Plugin, PluginKey, type Transaction } from '@tiptap/pm/state';
import { Decoration, DecorationSet, type EditorView } from '@tiptap/pm/view';
import { Suggestion, type SuggestionOptions } from '@tiptap/suggestion';
import { pasteParagraphs } from '../../lib/editorText';
import type { CommandItem } from '../../lib/slashCommands';

export interface FindMarks {
  re: RegExp | null;
  /** The block of the current match, or null. */
  active: number | null;
}

export const findKey = new PluginKey<{ marks: FindMarks; set: DecorationSet }>('find');

/** The matches in one block that starts at `offset`. */
function matchesIn(block: Node, offset: number, re: RegExp): Decoration[] {
  const out: Decoration[] = [];
  for (const m of block.textContent.matchAll(re)) {
    if (m[0] !== '') out.push(Decoration.inline(offset + 1 + m.index, offset + 1 + m.index + m[0].length, { nodeName: 'mark' }));
  }
  return out;
}

function decorate(doc: Node, re: RegExp | null): DecorationSet {
  if (!re) return DecorationSet.empty;
  const out: Decoration[] = [];
  doc.forEach((block, offset) => out.push(...matchesIn(block, offset, re)));
  return DecorationSet.create(doc, out);
}

/**
 * The marks after a change of the text: only the blocks that changed are searched again. A broad pattern marks
 * tens of thousands of words in a long Chapter, too many to make anew on every key.
 */
function redecorate(set: DecorationSet, before: Node, tr: Transaction, re: RegExp): DecorationSet {
  const { doc } = tr;
  const shortest = Math.min(before.childCount, doc.childCount);
  let head = 0;
  while (head < shortest && before.child(head) === doc.child(head)) head++;
  let tail = 0;
  while (tail < shortest - head && before.child(before.childCount - 1 - tail) === doc.child(doc.childCount - 1 - tail)) tail++;
  let from = 0;
  for (let i = 0; i < head; i++) from += doc.child(i).nodeSize;
  let to = from;
  const added: Decoration[] = [];
  for (let i = head; i < doc.childCount - tail; i++) {
    added.push(...matchesIn(doc.child(i), to, re));
    to += doc.child(i).nodeSize;
  }
  const mapped = set.map(tr.mapping, doc);
  // Only what lies inside: a mark that ends where the changed blocks start belongs to an unchanged one.
  const stale = mapped.find(from, to).filter((d) => d.from < to && d.to > from);
  return mapped.remove(stale).add(doc, added);
}

/** Marks what the find row searches for. */
export const Find = Extension.create({
  name: 'find',
  addProseMirrorPlugins() {
    return [
      new Plugin({
        key: findKey,
        state: {
          init: () => ({ marks: { re: null, active: null } as FindMarks, set: DecorationSet.empty }),
          apply(tr, value, old) {
            const marks = (tr.getMeta(findKey) as FindMarks | undefined) ?? value.marks;
            if (marks.re !== value.marks.re) return { marks, set: decorate(tr.doc, marks.re) };
            if (tr.docChanged && marks.re) return { marks, set: redecorate(value.set, old.doc, tr, marks.re) };
            return marks === value.marks ? value : { marks, set: value.set };
          },
        },
        props: {
          // While words are marked, paragraphs off the screen are not drawn (editor.css).
          attributes: (state): Record<string, string> => (findKey.getState(state)?.marks.re ? { class: 'finding' } : {}),
          decorations(state) {
            const found = findKey.getState(state);
            const active = found?.marks.re ? found.marks.active : null;
            if (!found || active === null || active >= state.doc.childCount) return found?.set;
            let offset = 0;
            for (let i = 0; i < active; i++) offset += state.doc.child(i).nodeSize;
            return found.set.add(state.doc, [Decoration.node(offset, offset + state.doc.child(active).nodeSize, { class: 'find-current' })]);
          },
        },
      }),
    ];
  },
});

/** Puts plain text at the selection; several paragraphs join the one they are pasted into at both ends. */
export function insertPlainText(view: EditorView, text: string) {
  const parts = pasteParagraphs(text);
  if (parts.length === 0) return;
  const { state } = view;
  if (parts.length === 1) {
    // Spaces at the ends of a single line are what the author copied.
    view.dispatch(state.tr.insertText(text.replace(/[\r\n\t\u2028\u2029]+/g, ' ')).scrollIntoView());
    return;
  }
  const paragraph = state.schema.nodes.paragraph;
  const slice = new Slice(Fragment.from(parts.map((p) => paragraph.create(null, state.schema.text(p)))), 1, 1);
  view.dispatch(state.tr.replaceSelection(slice).scrollIntoView());
}

/** The text of a clipboard or a drag: only the text of pictures, tables and links. */
export function plainTextOf(data: DataTransfer): string {
  const text = data.getData('text/plain');
  if (text) return text;
  const html = data.getData('text/html');
  return html ? (new DOMParser().parseFromString(html, 'text/html').body.textContent ?? '') : '';
}

export const Keys = Extension.create<{ onUp: () => boolean }>({
  name: 'chapterKeys',
  addOptions: () => ({ onUp: () => false }),
  addKeyboardShortcuts() {
    return {
      // Line breaks inside a paragraph come with rich text (spec 023).
      'Shift-Enter': () => this.editor.commands.splitBlock(),
      // From the first line of the text to the title line.
      ArrowUp: () => {
        const { selection } = this.editor.state;
        return selection.empty && selection.$head.index(0) === 0 && this.editor.view.endOfTextblock('up') && this.options.onUp();
      },
    };
  },
});

export interface CommandRender {
  items: (query: string, editor: Editor) => CommandItem[];
  render: NonNullable<SuggestionOptions<CommandItem, CommandItem>['render']>;
  run: (editor: Editor, item: CommandItem, range: { from: number; to: number }) => void;
}

/** The "/" menu: at the start of a paragraph or after a space. */
export const Commands = Extension.create<CommandRender>({
  name: 'slashCommands',
  addProseMirrorPlugins() {
    return [
      Suggestion<CommandItem, CommandItem>({
        editor: this.editor,
        char: '/',
        allowedPrefixes: [' ', '\u00a0'],
        items: ({ query, editor }) => this.options.items(query, editor),
        command: ({ editor, range, props }) => this.options.run(editor, props, range),
        render: this.options.render,
      }),
    ];
  },
});

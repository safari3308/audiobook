import { Extension, type Editor } from '@tiptap/core';
import { Fragment, Slice, type Node } from '@tiptap/pm/model';
import { Plugin, PluginKey } from '@tiptap/pm/state';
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

function decorate(doc: Node, { re, active }: FindMarks): DecorationSet {
  if (!re) return DecorationSet.empty;
  const out: Decoration[] = [];
  doc.forEach((block, offset, index) => {
    if (index === active) out.push(Decoration.node(offset, offset + block.nodeSize, { class: 'find-current' }));
    for (const m of block.textContent.matchAll(re)) {
      if (m[0] !== '') out.push(Decoration.inline(offset + 1 + m.index, offset + 1 + m.index + m[0].length, { nodeName: 'mark' }));
    }
  });
  return DecorationSet.create(doc, out);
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
          apply(tr, value) {
            const marks = (tr.getMeta(findKey) as FindMarks | undefined) ?? value.marks;
            return marks !== value.marks || tr.docChanged ? { marks, set: decorate(tr.doc, marks) } : value;
          },
        },
        props: { decorations: (state) => findKey.getState(state)?.set },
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

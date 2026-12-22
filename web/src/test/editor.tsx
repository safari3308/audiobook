import { act, screen } from '@testing-library/react';
import type { Paragraph, TextSave } from '../api/books';
import type { Editor } from '@tiptap/core';
import { cleanMarked } from '../lib/marks';

/** The Tiptap editor behind the page's text box. */
export async function findEditor(): Promise<Editor> {
  const box = await screen.findByRole('textbox', { name: 'Chapter text' });
  return (box as HTMLElement & { editor: Editor }).editor;
}

/** Position of an offset inside a block of the text. */
export function at(editor: Editor, block: number, offset: number | 'end' = 'end') {
  let pos = 0;
  for (let i = 0; i < block; i++) pos += editor.state.doc.child(i).nodeSize;
  return pos + 1 + (offset === 'end' ? editor.state.doc.child(block).content.size : offset);
}

/** Puts the cursor at a place in a block, as a click there would. */
export function place(editor: Editor, block: number, offset: number | 'end' = 'end') {
  act(() => {
    editor.commands.setTextSelection(at(editor, block, offset));
  });
}

/** Types at the cursor. jsdom has no text input, so it goes through the editor. */
export function write(editor: Editor, text: string) {
  act(() => {
    editor.view.dispatch(editor.state.tr.insertText(text));
  });
}

export interface Server {
  /** Requests that changed something, as "METHOD url body". */
  calls: string[];
  /** The texts of the Chapter as saved. */
  texts: () => string[];
  /** While true, saving fails as if the server were stopped. */
  down: boolean;
  routes: Record<string, unknown>;
}

/** Routes for one Chapter that save like the real server does. */
export function chapterServer(base: string, chapter: { id: string; title: string; paragraphs: Paragraph[] } & Record<string, unknown>): Server {
  let version = 1;
  let present: Record<string, unknown> & { title: string; paragraphs: Paragraph[] } = { excluded: false, headingTitle: false, ...chapter };
  const body = () => ({ ...present, version: String(version) });
  const server: Server = {
    calls: [],
    down: false,
    texts: () => present.paragraphs.map((p) => p.sentences.map((s) => s.text).join(' ')),
    routes: {
      [base]: () => body(),
      [`PUT ${base}/text`]: (init?: RequestInit) => {
        if (server.down) throw new TypeError('Failed to fetch');
        server.calls.push(`PUT ${String(init?.body)}`);
        const save = JSON.parse(String(init?.body)) as TextSave;
        if (save.base !== String(version)) return new Response(JSON.stringify({ error: 'changed meanwhile', current: body() }), { status: 409 });
        const formatted = present.paragraphs.some((p) => p.kind === 'quote' || p.kind === 'break' || p.sentences.some((s) => s.marks?.length));
        if (formatted && !save.formatted) return new Response(JSON.stringify({ error: 'reload the page' }), { status: 400 });
        // As the server: text and formatting are cleaned, a heading holds none, empty paragraphs go, breaks stay.
        const paragraphs: Paragraph[] = save.paragraphs.flatMap((p, i): Paragraph[] => {
          if (p.kind === 'break') return [{ kind: 'break', sentences: [] }];
          const { text, marks } = cleanMarked(p.text, p.kind === 'heading' ? [] : (p.marks ?? []));
          return text ? [{ kind: p.kind, sentences: [{ id: `v${version}-${i}`, text, ...(marks.length ? { marks } : {}) }] }] : [];
        });
        if (save.readAloud) paragraphs.unshift({ kind: 'heading', sentences: [{ id: `v${version}-t`, text: save.title }] });
        present = { ...present, title: save.title, headingTitle: save.readAloud, paragraphs };
        version++;
        return body();
      },
    },
  };
  return server;
}

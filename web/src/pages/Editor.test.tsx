import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { rememberFind } from '../lib/chapterSearch';
import { resetSavers } from '../lib/saver';
import { at, chapterServer, findEditor, place, write } from '../test/editor';
import { routeFetch } from '../test/helpers';
import { choose, historyGo, openMenu, renderStudio } from '../test/studio';

const stat = (id: string, title: string, extra = {}) => ({ id, title, excluded: false, paragraphCount: 3, characterCount: 100, ...extra });
const detail = {
  id: 'b1', title: 'Dế Mèn', author: '', language: 'vi', voice: 'v', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: false, chapterCount: 3, createdAt: '', updatedAt: '1', undoSplit: false, contributors: [], credits: '',
  chapters: [stat('c1', 'Chương 1'), stat('c2', 'Chương 2'), stat('c3', 'Chương 3')],
};
const text = (...texts: string[]) => texts.map((t) => ({ kind: 'text' as const, sentences: [{ id: t, text: t }] }));
const tts = { reachable: true, ffmpeg: true, voices: [{ id: 'v', name: 'v', gender: 'male', description: '', languages: ['vi'] }] };
const base = '/api/studio/books/b1/chapters/c1';
const other = '/api/studio/books/b1/chapters/c2';
const refuse = (status: number, error: string) => () => new Response(JSON.stringify({ error }), { status });

beforeEach(() => {
  activateLocale('en');
  sessionStorage.clear();
  rememberFind('b1', { pattern: '', open: false });
});
afterEach(() => vi.unstubAllGlobals());

function page(routes: Record<string, unknown> = {}, chapter: Record<string, unknown> = {}, path = '/books/b1/chapters/c1') {
  const server = chapterServer(base, { id: 'c1', title: 'Chương 1', paragraphs: text('Một.', 'Hai.', 'Ba.'), ...chapter });
  const fetchMock = routeFetch({
    '/api/studio/tts?lang=vi': tts,
    '/api/studio/books/b1/narration': { job: null, chapters: [] },
    '/api/studio/books/b1': detail,
    'POST /api/studio/books/b1/scan': { chapters: [], first: { id: '', heading: '' } },
    [other]: { id: 'c2', title: 'Chương 2', excluded: false, headingTitle: false, version: '1', paragraphs: text('Của hai.') },
    ...server.routes,
    ...routes,
  });
  renderStudio(path);
  return { server, fetchMock };
}

const made = (fetchMock: ReturnType<typeof routeFetch>, method: string, end: string) =>
  fetchMock.mock.calls.filter(([u, i]) => i?.method === method && String(u).endsWith(end)).map(([, i]) => (i?.body ? JSON.parse(String(i.body)) : null));
const status = () => within(screen.getByRole('toolbar', { name: 'Chapter' })).getByRole('status').textContent;
const title = () => screen.getByRole('textbox', { name: 'Chapter title' }) as HTMLTextAreaElement;
const saved = () => waitFor(() => expect(status()).toBe('Saved'), { timeout: 4000 });
const openCommands = async (query = '') => {
  const editor = await findEditor();
  place(editor, 1);
  write(editor, ` /${query}`);
  return { editor, list: within(await screen.findByRole('listbox', { name: 'Commands' })) };
};
/** Sends a key to the text, as the editor gets it. */
const key = (element: Element, name: string, extra = {}) => act(() => void fireEvent.keyDown(element, { key: name, ...extra }));

describe('typing in a Chapter', () => {
  it('saves title and text by itself, without a Save button', async () => {
    const { server } = page();
    const editor = await findEditor();
    expect(status()).toBe('Saved');
    place(editor, 0);
    write(editor, ' Thêm.');
    expect(status()).toBe('Saving…');
    await saved();
    expect(server.texts()).toEqual(['Một. Thêm.', 'Hai.', 'Ba.']);
    await userEvent.type(title(), ' mới{Enter}');
    expect(document.activeElement).toBe(editor.view.dom);
    await saved();
    expect(server.calls.at(-1)).toContain('"title":"Chương 1 mới"');
    expect(screen.queryByRole('button', { name: /^(Save|Edit|Rename)$/ })).toBeNull();
  });

  it('writes nothing when a Chapter is only opened and left', async () => {
    const { server } = page();
    await findEditor();
    await userEvent.click(screen.getByRole('link', { name: 'Chương 2' }));
    await screen.findByText('Của hai.');
    expect(server.calls).toEqual([]);
  });

  it('keeps the text while saving fails, and saves it once the server is back', async () => {
    const { server } = page();
    const editor = await findEditor();
    server.down = true;
    place(editor, 2);
    write(editor, ' Bốn.');
    await waitFor(() => expect(status()).toBe('Not saved. Trying again.'), { timeout: 4000 });
    const reload = new Event('beforeunload', { cancelable: true });
    window.dispatchEvent(reload);
    expect(reload.defaultPrevented).toBe(true);
    // Leaving asks first, and the text is still there afterwards.
    await userEvent.click(screen.getByRole('link', { name: 'Chương 2' }));
    const dialog = within(screen.getByRole('alertdialog'));
    await userEvent.click(dialog.getByRole('button', { name: 'Cancel' }));
    expect(screen.getByText('Ba. Bốn.')).toBeTruthy();
    await userEvent.click(screen.getByRole('link', { name: 'Chương 2' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Leave' }));
    await screen.findByText('Của hai.');
    await userEvent.click(screen.getByRole('link', { name: 'Chương 1' }));
    expect(await screen.findByText('Ba. Bốn.')).toBeTruthy();
    server.down = false;
    await saved();
    expect(server.texts()[2]).toBe('Ba. Bốn.');
  });

  it('does not act on text that is not saved', async () => {
    const { server, fetchMock } = page();
    const editor = await findEditor();
    server.down = true;
    place(editor, 0);
    write(editor, ' x');
    await choose('Chapter actions', 'Merge with next chapter');
    await waitFor(() => expect(screen.getByText(/is not saved, so nothing was done/)).toBeTruthy());
    await choose('Book actions', 'Publish');
    expect(screen.queryByRole('dialog')).toBeNull();
    await userEvent.click(within(screen.getByRole('toolbar', { name: 'Chapter' })).getByRole('button', { name: 'Narrate' }));
    expect(made(fetchMock, 'POST', '/merge-next')).toEqual([]);
    expect(made(fetchMock, 'POST', '/narration')).toEqual([]);
  });

  it('saves before narrating', async () => {
    const { server, fetchMock } = page({ 'POST /api/studio/books/b1/narration': { started: true } });
    const editor = await findEditor();
    place(editor, 0);
    write(editor, ' x');
    await userEvent.click(within(screen.getByRole('toolbar', { name: 'Chapter' })).getByRole('button', { name: 'Narrate' }));
    await waitFor(() => expect(made(fetchMock, 'POST', '/narration')).toHaveLength(1));
    const order = fetchMock.mock.calls.map(([u, i]) => `${i?.method ?? 'GET'} ${String(u)}`);
    expect(order.indexOf(`PUT ${base}/text`)).toBeLessThan(order.indexOf('POST /api/studio/books/b1/narration'));
    expect(server.texts()[0]).toBe('Một. x');
  });

  it('asks which text to keep when the Chapter was changed elsewhere', async () => {
    for (const choice of ['Keep mine', 'Use the other text']) {
      const theirs = { id: 'c1', title: 'Chương 1', excluded: false, headingTitle: false, version: '9', paragraphs: text('Của tab kia.') };
      let conflict = true;
      const { fetchMock } = page({
        [base]: () => (conflict ? { ...theirs, version: '1', paragraphs: text('Một.') } : theirs),
        [`PUT ${base}/text`]: (init?: RequestInit) => {
          const save = JSON.parse(String(init?.body));
          if (conflict) return new Response(JSON.stringify({ error: 'changed', current: theirs }), { status: 409 });
          return { ...theirs, version: '10', paragraphs: text(...save.paragraphs.map((p: { text: string }) => p.text)) };
        },
        [`POST ${base}/versions`]: () => {
          conflict = false;
          return 204;
        },
      });
      const editor = await findEditor();
      place(editor, 0);
      write(editor, ' Của tôi.');
      const note = await screen.findByText(/changed somewhere else/, {}, { timeout: 4000 });
      if (choice === 'Keep mine') conflict = false;
      await userEvent.click(within(note.parentElement!).getByRole('button', { name: choice }));
      if (choice === 'Keep mine') {
        await saved();
        expect(made(fetchMock, 'PUT', '/text').at(-1)).toMatchObject({ keep: true, base: '9' });
        expect(screen.getByText('Một. Của tôi.')).toBeTruthy();
      } else {
        expect(await screen.findByText('Của tab kia.')).toBeTruthy();
        expect(made(fetchMock, 'POST', '/versions')[0].paragraphs).toEqual([{ kind: 'text', text: 'Một. Của tôi.' }]);
      }
      expect(screen.queryByText(/changed somewhere else/)).toBeNull();
      cleanupPage();
    }
  });

  it('does not save an empty Chapter, and offers Leave out and Delete', async () => {
    const { server } = page({ 'PATCH /api/studio/books/b1/chapters': 204 }, { paragraphs: text('Một.') });
    const editor = await findEditor();
    act(() => void editor.commands.setContent({ type: 'doc', content: [{ type: 'paragraph' }] }, { emitUpdate: true }));
    const note = await screen.findByText('A chapter with no text is not saved.', {}, { timeout: 4000 });
    expect(within(note.parentElement!).getByRole('button', { name: 'Leave out' })).toBeTruthy();
    expect(within(note.parentElement!).getByRole('button', { name: 'Delete Chapter' })).toBeTruthy();
    expect(server.calls).toEqual([]);
  });

  it('restores the old title when the line is left empty', async () => {
    const { server } = page();
    await findEditor();
    await userEvent.clear(title());
    await userEvent.tab();
    expect(title().value).toBe('Chương 1');
    expect(server.calls).toEqual([]);
  });

  it('keeps the title when Read title aloud is turned off, and leaves the heading out', async () => {
    const paragraphs = [{ kind: 'heading' as const, sentences: [{ id: 'h', text: 'Chương 1' }] }, ...text('Một.')];
    const { server } = page({}, { headingTitle: true, paragraphs });
    const editor = await findEditor();
    expect(editor.state.doc.childCount).toBe(1);
    const readAloud = screen.getByRole('switch', { name: 'Read title aloud' }) as HTMLInputElement;
    expect(readAloud.title).toBe('Only about the title; to leave the chapter out of narration, set it to Text only or Leave out.');
    expect(readAloud.checked).toBe(true);
    await userEvent.click(readAloud);
    await saved();
    expect(server.texts()).toEqual(['Một.']);
    expect(title().value).toBe('Chương 1');
  });
});

describe('the keyboard', () => {
  it('moves between the title line and the text, and splits a paragraph with Shift+Enter', async () => {
    page();
    const editor = await findEditor();
    title().focus();
    title().setSelectionRange(0, 0);
    key(title(), 'ArrowDown'); // not at the end of the line
    expect(document.activeElement).toBe(title());
    key(title(), 'Enter', { isComposing: true });
    expect(document.activeElement).toBe(title());
    title().setSelectionRange(title().value.length, title().value.length);
    key(title(), 'ArrowDown', { altKey: true });
    expect(document.activeElement).toBe(title());
    key(title(), 'ArrowDown');
    expect(document.activeElement).toBe(editor.view.dom);
    vi.spyOn(editor.view, 'endOfTextblock').mockReturnValue(true);
    place(editor, 1, 0);
    key(editor.view.dom, 'ArrowUp');
    expect(document.activeElement).toBe(editor.view.dom); // only from the first paragraph
    place(editor, 0, 2);
    key(editor.view.dom, 'ArrowUp');
    expect(document.activeElement).toBe(title());
    place(editor, 0, 2);
    key(editor.view.dom, 'Enter', { shiftKey: true });
    expect(editor.state.doc.childCount).toBe(3);
    expect(editor.state.doc.child(0).child(1).type.name).toBe('hardBreak');
  });

  it('takes dropped text as plain text only', async () => {
    page();
    const editor = await findEditor();
    place(editor, 0);
    vi.spyOn(editor.view, 'posAtCoords').mockReturnValue({ pos: 1, inside: 0 } as ReturnType<typeof editor.view.posAtCoords>);
    fireEvent.drop(editor.view.dom, { dataTransfer: { getData: (type: string) => (type === 'text/plain' ? 'Thả ' : ''), files: [] } });
    expect(editor.getHTML()).toBe('<p>Thả Một.</p><p>Hai.</p><p>Ba.</p>');
  });

  it('turns a paragraph into a heading and back from the handle, and finds in the title', async () => {
    const heading = [{ kind: 'heading' as const, sentences: [{ id: 'h', text: 'Chương 1' }] }, ...text('Một.', 'Hai.')];
    const { server } = page({}, { headingTitle: true, paragraphs: heading });
    const editor = await findEditor();
    await choose('Paragraph actions', 'Heading');
    expect(editor.state.doc.child(0).type.name).toBe('heading');
    await choose('Paragraph actions', 'Text');
    expect(editor.state.doc.child(0).type.name).toBe('paragraph');
    await userEvent.click(screen.getByRole('button', { name: 'Find in chapter' }));
    await userEvent.type(screen.getByLabelText('Search paragraphs (regular expression)'), 'Chương');
    expect(title().className).toContain('ring-2');
    expect(server.texts()[0]).toBe('Chương 1');
  });
});

describe('the commands of a Chapter', () => {
  it('starts at the first command that can run here', async () => {
    page();
    const editor = await findEditor();
    place(editor, 2);
    write(editor, ' /');
    const list = within(await screen.findByRole('listbox', { name: 'Commands' }));
    expect(list.getAllByRole('option').map((o) => o.getAttribute('aria-selected'))).toEqual(['false', 'true', 'false', 'false', 'false', 'false', 'false']);
  });

  it('lists commands after "/" and runs them with the keyboard', async () => {
    const { server } = page();
    const { editor, list } = await openCommands();
    expect(list.getAllByRole('option').map((o) => o.getAttribute('aria-selected'))).toEqual(['true', 'false', 'false', 'false', 'false', 'false', 'false']);
    await waitFor(() => expect(editor.view.dom.getAttribute('aria-activedescendant')).toBe(list.getAllByRole('option')[0].id));
    key(editor.view.dom, 'ArrowDown');
    key(editor.view.dom, 'ArrowDown');
    key(editor.view.dom, 'Enter');
    expect(screen.queryByRole('listbox', { name: 'Commands' })).toBeNull();
    expect(editor.state.doc.child(1).type.name).toBe('heading');
    expect(editor.state.doc.child(1).textContent).toBe('Hai. ');
    await saved();
    expect(server.calls.at(-1)).toContain('{"kind":"heading","text":"Hai. "}');
  });

  it('keeps the "/" as text after Escape, and does not open inside a word', async () => {
    page();
    const { editor } = await openCommands('he');
    key(editor.view.dom, 'Escape');
    expect(screen.queryByRole('listbox', { name: 'Commands' })).toBeNull();
    expect(editor.state.doc.child(1).textContent).toBe('Hai. /he');
    write(editor, ' 24/he'); // "he" matches a command, so a list that did open would show
    await act(async () => {}); // the list is filled a step after the typing
    expect(screen.queryByRole('listbox', { name: 'Commands' })).toBeNull();
  });

  it('splits at the cursor after saving, and offers Undo on the new Chapter', async () => {
    const tail = { id: 'n1', title: 'Hai.', excluded: false, headingTitle: false, version: '1', undoSplit: true, splitFrom: 'c1', paragraphs: text('Hai.', 'Ba.') };
    const { server, fetchMock } = page({
      [`POST ${base}/split-at`]: () => new Response(JSON.stringify({ id: 'n1', title: 'Hai.' }), { status: 201 }),
      '/api/studio/books/b1/chapters/n1': tail,
      [`POST ${base.replace('c1', 'n1')}/split-at/undo`]: 204,
    });
    const editor = await findEditor();
    place(editor, 1, 0);
    write(editor, '/split');
    const list = within(await screen.findByRole('listbox', { name: 'Commands' }));
    await userEvent.click(list.getByRole('option', { name: /Split chapter/ }));
    await waitFor(() => expect(made(fetchMock, 'POST', '/split-at')).toEqual([{ base: '1', paragraph: 1, text: 'Hai.', before: '' }]));
    expect(server.calls).toEqual([]); // the "/split" was typed and removed again
    const note = (await screen.findByText('New chapter created.')).parentElement!;
    await userEvent.click(within(note).getByRole('button', { name: 'Undo' }));
    await waitFor(() => expect(made(fetchMock, 'POST', '/split-at/undo')).toHaveLength(1));
    expect(await screen.findByText('Một.')).toBeTruthy();
  });

  it('splits in the middle of a paragraph from the saved text', async () => {
    const { server, fetchMock } = page({ [`POST ${base}/split-at`]: () => new Response(JSON.stringify({ id: 'c2' }), { status: 201 }) }, { paragraphs: text('Một hai ba.') });
    const editor = await findEditor();
    place(editor, 0, 4);
    act(() => void editor.commands.splitBlock());
    place(editor, 0);
    write(editor, ' rưỡi');
    place(editor, 1, 3);
    write(editor, ' /split');
    await userEvent.click(within(await screen.findByRole('listbox', { name: 'Commands' })).getByRole('option', { name: /Split chapter/ }));
    await waitFor(() => expect(made(fetchMock, 'POST', '/split-at')).toEqual([{ base: '2', paragraph: 1, text: 'hai  ba.', before: 'hai ' }]));
    expect(server.texts()).toEqual(['Một rưỡi', 'hai ba.']);
  });

  it('says why a chapter cannot be split at its start or end', async () => {
    page();
    const editor = await findEditor();
    for (const [block, offset, reason] of [[0, 0, 'Not at the very start of the chapter'], [2, 'end', 'Not at the very end of the chapter']] as const) {
      place(editor, block, offset);
      write(editor, offset === 0 ? '/split' : ' /split');
      const option = within(await screen.findByRole('listbox', { name: 'Commands' })).getByRole('option', { name: /Split chapter/ });
      expect(option.getAttribute('aria-disabled')).toBe('true');
      expect(option.textContent).toContain(reason);
      key(editor.view.dom, 'Enter');
      await userEvent.click(option);
      expect(editor.state.doc.child(block).textContent).toContain('/split');
      act(() => void editor.commands.deleteRange({ from: at(editor, block, 0), to: at(editor, block) }));
      write(editor, block === 0 ? 'Một.' : 'Ba.');
    }
  });

  it('keeps text typed while another action rewrites the Chapter, and asks', async () => {
    let finish: (status: number) => void = () => {};
    let merged = false;
    const { fetchMock } = page({
      [`POST ${base}/merge-next`]: () => new Promise<number>((r) => (finish = r)),
      [`PUT ${base}/text`]: () => {
        const current = { id: 'c1', title: 'Chương 1', excluded: false, headingTitle: false, version: '2', paragraphs: text('Một.', 'Gộp.') };
        return merged ? new Response(JSON.stringify({ error: 'changed', current }), { status: 409 }) : current;
      },
    });
    const editor = await findEditor();
    await choose('Chapter actions', 'Merge with next chapter');
    await waitFor(() => expect(made(fetchMock, 'POST', '/merge-next')).toHaveLength(1));
    place(editor, 0);
    write(editor, ' Gõ thêm.');
    merged = true;
    await act(async () => finish(204));
    expect(await screen.findByText(/changed somewhere else/, {}, { timeout: 4000 })).toBeTruthy();
    expect(screen.getByText('Một. Gõ thêm.')).toBeTruthy();
  });

  it('merges with the next chapter only after confirming', async () => {
    const { fetchMock } = page({ [`POST ${base}/merge-next`]: 204 });
    const { editor, list } = await openCommands('gộp');
    await userEvent.click(list.getByRole('option', { name: /Merge with next chapter/ }));
    expect(editor.state.doc.child(1).textContent).toBe('Hai. ');
    expect(made(fetchMock, 'POST', '/merge-next')).toEqual([]);
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Merge' }));
    await waitFor(() => expect(made(fetchMock, 'POST', '/merge-next')).toHaveLength(1));
  });

  it('offers no split or merge in the Introduction', async () => {
    page({}, { kind: 'introduction' });
    const { list } = await openCommands();
    expect(list.getAllByRole('option').map((o) => o.textContent)).toEqual(['Heading/heading', 'Text/text', 'Quote/quote', 'Scene break/scene-break']);
  });

  it('has the same commands and Delete on the paragraph handle', async () => {
    const { server } = page();
    const editor = await findEditor();
    const menu = await openMenu('Paragraph actions');
    expect(menu.getAllByRole('menuitem').map((m) => m.textContent)).toEqual([
      'Split chapterNot at the very start of the chapter', 'Merge with next chapter', 'Heading', 'Quote', 'Scene break', 'Delete paragraph',
    ]);
    await userEvent.click(menu.getByRole('menuitem', { name: 'Delete paragraph' }));
    expect(editor.state.doc.childCount).toBe(2);
    expect(document.activeElement).toBe(editor.view.dom);
    await saved();
    expect(server.texts()).toEqual(['Hai.', 'Ba.']);
    act(() => void editor.commands.undo());
    await waitFor(() => expect(server.texts()).toEqual(['Một.', 'Hai.', 'Ba.']), { timeout: 4000 });
  });

  it('pastes what a Chapter supports, and plain text with Shift held', async () => {
    const { server } = page({}, { paragraphs: text('Một.') });
    const editor = await findEditor();
    place(editor, 0);
    const paste = (data: Record<string, string>) => fireEvent.paste(editor.view.dom, { clipboardData: { getData: (type: string) => data[type] ?? '', files: [] } });
    act(() => void paste({ 'text/plain': ' Hai.\n\nBa.  \n' }));
    expect(editor.getHTML()).toBe('<p>Một.Hai.</p><p>Ba.</p>');
    act(() => void paste({ 'text/html': '<table><tr><td>Bốn</td><td>năm</td></tr></table><img src="x" onerror="alert(1)"><script>alert(2)</script>' }));
    expect(editor.getHTML()).not.toMatch(/img|script|table|alert/);
    expect(editor.state.doc.textContent).toContain('Bốn năm');
    key(editor.view.dom, 'v', { shiftKey: true, ctrlKey: true });
    const before = editor.getHTML();
    act(() => void paste({ 'text/plain': 'trơn', 'text/html': '<b>đậm</b>' }));
    expect(editor.getHTML()).not.toBe(before);
    expect(editor.getHTML()).toContain('trơn');
    expect(editor.getHTML()).not.toContain('<strong>');
    await saved();
    expect(server.texts().join(' ')).toContain('trơn');
  });
});

describe('the Versions of a Chapter', () => {
  const versions = {
    [`${base}/versions`]: [{ n: 2, time: '2026-07-24T10:00:00Z', title: 'Chương 1' }, { n: 1, time: '2026-07-23T10:00:00Z', title: 'Cũ' }],
    [`${base}/versions/1`]: { n: 1, time: '2026-07-23T10:00:00Z', title: 'Cũ', paragraphs: text('Một.', 'Hai cũ.') },
  };

  it('lists them, marks what differs, restores, and closes with Back', async () => {
    const { fetchMock } = page({ ...versions, [`POST ${base}/versions/1/restore`]: { id: 'c1', title: 'Chương 1', excluded: false, headingTitle: false, version: '9', paragraphs: text('Một.', 'Hai cũ.') } });
    await findEditor();
    await choose('Chapter actions', 'Versions');
    const view = within(await screen.findByRole('region', { name: 'Versions' }));
    await waitFor(() => expect(document.activeElement).toBe(view.getByRole('button', { name: 'Back to the text' })));
    await userEvent.click((await view.findAllByRole('button', { name: /Cũ/ }))[0]);
    const changed = () => view.getByRole('button', { name: 'Restore' }).closest('.grid')!.querySelectorAll('[data-changed]');
    await waitFor(() => expect(view.getByText('Hai cũ.')).toBeTruthy());
    expect([...changed()].map((p) => p.textContent)).toEqual(['Changed: Hai cũ.']);
    await historyGo(-1);
    expect(screen.queryByRole('region', { name: 'Versions' })).toBeNull();
    await historyGo(1);
    const again = within(await screen.findByRole('region', { name: 'Versions' }));
    await userEvent.click((await again.findAllByRole('button', { name: /Cũ/ }))[0]);
    await userEvent.click(await again.findByRole('button', { name: 'Restore' }));
    await waitFor(() => expect(screen.queryByRole('region', { name: 'Versions' })).toBeNull());
    expect(made(fetchMock, 'POST', '/restore')).toEqual([{ base: '1' }]);
    await findEditor();
    await waitFor(() => expect(document.activeElement).toBe(screen.getByTestId('chapter-text')));
  });

  it('says why a restore failed, and closes with Escape', async () => {
    page({ ...versions, [`POST ${base}/versions/1/restore`]: refuse(409, 'this chapter was changed meanwhile') });
    await findEditor();
    await choose('Chapter actions', 'Versions');
    const view = within(await screen.findByRole('region', { name: 'Versions' }));
    await userEvent.click((await view.findAllByRole('button', { name: /Cũ/ }))[0]);
    await userEvent.click(await view.findByRole('button', { name: 'Restore' }));
    expect((await view.findByRole('alert')).textContent).toBe('this chapter was changed meanwhile');
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('region', { name: 'Versions' })).toBeNull());
    expect(document.activeElement).toBe(screen.getByTestId('chapter-text'));
  });
});

function cleanupPage() {
  cleanup();
  resetSavers();
  localStorage.clear();
}

// Ways text could be lost, or an action could do the wrong thing without saying so.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { rememberFind } from '../lib/chapterSearch';
import { chapterServer, findEditor, place, write } from '../test/editor';
import { routeFetch } from '../test/helpers';
import { choose, historyGo, renderStudio } from '../test/studio';

const stat = (id: string, title: string, extra = {}) => ({ id, title, excluded: false, paragraphCount: 3, characterCount: 100, ...extra });
const detail = {
  id: 'b1', title: 'Dế Mèn', author: 'Tô Hoài', language: 'vi', sourceFormat: 'txt', sourceFileName: 'a.txt', hasCover: false,
  voice: 'v', speed: 1, chapterCount: 2, createdAt: '2026-07-24T10:00:00Z', updatedAt: '2026-07-24T10:00:00Z',
  chapters: [stat('c1', 'Chương 1'), stat('c2', 'Chương 2')],
};
const text = (...texts: string[]) => texts.map((t) => ({ kind: 'text' as const, sentences: [{ id: t, text: t }] }));
const tts = { reachable: true, ffmpeg: true, voices: [{ id: 'v', name: 'v', gender: 'male', description: '', languages: ['vi'] }] };
const base = '/api/studio/books/b1/chapters/c1';
const other = '/api/studio/books/b1/chapters/c2';

beforeEach(() => {
  activateLocale('en');
  sessionStorage.clear();
  rememberFind('b1', { pattern: '', open: false });
  window.history.replaceState(null, '');
});
afterEach(() => vi.unstubAllGlobals());

interface Options {
  chapter?: Record<string, unknown>;
  second?: Record<string, unknown>;
  book?: Record<string, unknown>;
  path?: Parameters<typeof renderStudio>[0];
}

function page(routes: Record<string, unknown> = {}, { chapter = {}, second = {}, book = {}, path = '/books/b1/chapters/c1' }: Options = {}) {
  const server = chapterServer(base, { id: 'c1', title: 'Chương 1', paragraphs: text('Một.', 'Hai.', 'Ba.'), ...chapter });
  const next = chapterServer(other, { id: 'c2', title: 'Chương 2', paragraphs: text('Của hai.'), ...second });
  const table: Record<string, unknown> = {
    '/api/studio/tts?lang=vi': tts,
    '/api/studio/books/b1/narration': { job: null, chapters: [] },
    '/api/studio/books/b1': { ...detail, ...book },
    'POST /api/studio/books/b1/scan': { chapters: [], first: { id: '', heading: '' } },
    'POST /api/studio/books/b1/narration': { started: true },
    ...server.routes,
    ...next.routes,
    ...routes,
  };
  const fetchMock = routeFetch(table);
  renderStudio(path);
  return { server, next, fetchMock, routes: table };
}

const made = (fetchMock: ReturnType<typeof routeFetch>, method: string, end: string) =>
  fetchMock.mock.calls.filter(([u, i]) => i?.method === method && String(u).endsWith(end)).map(([, i]) => (i?.body ? JSON.parse(String(i.body)) : null));
const toolbar = () => within(screen.getByRole('toolbar', { name: 'Chapter' }));
const status = () => toolbar().getByRole('status').textContent;
const title = () => screen.getByRole('textbox', { name: 'Chapter title' }) as HTMLTextAreaElement;
const readAloud = () => screen.getByRole('switch', { name: 'Read title aloud' }) as HTMLInputElement;
const saved = () => waitFor(() => expect(status()).toBe('Saved'), { timeout: 4000 });
const narrateButton = () => toolbar().getByRole('button', { name: /^Narrate/ });
const narrateAll = () => within(screen.getByRole('banner')).getByRole('button', { name: /^Narrate/ });
const open = (name: string) => userEvent.click(screen.getByRole('link', { name }));
const leaveAnyway = async () => userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Leave' }));
const later = () => {
  let answer: (value: unknown) => void = () => {};
  const promise = new Promise((resolve) => (answer = resolve));
  return { promise, answer: (value: unknown) => act(async () => answer(value)) };
};
/** The server's Chapter after something else rewrote it. */
const rewrite = (server: ReturnType<typeof chapterServer>, base: string, ...texts: string[]) => {
  const put = server.routes[`PUT ${base}/text`] as (init: RequestInit) => { version: string };
  const now = (server.routes[base] as () => { version: string; title: string })();
  return put({ body: JSON.stringify({ base: now.version, title: now.title, readAloud: false, paragraphs: texts.map((t) => ({ kind: 'text', text: t })) }) });
};
const conflict = () => screen.findByText(/was changed somewhere else/, undefined, { timeout: 4000 });

/** Leaves Chapter 2 with text the server does not have, and returns to Chapter 1. */
async function unsavedSecond(edit: () => Promise<void>) {
  await findEditor();
  await open('Chương 2');
  await screen.findByText('Của hai.');
  await edit();
  await open('Chương 1');
  if (screen.queryByRole('alertdialog')) await leaveAnyway();
  await screen.findByText('Một.');
}

describe('merging the next Chapter', () => {
  it.each(['menu', 'command'])('does not take a next Chapter whose text is not saved, by the %s', async (how) => {
    const { next, fetchMock } = page({ [`POST ${base}/merge-next`]: 204 });
    next.down = true;
    await unsavedSecond(async () => {
      const editor = await findEditor();
      place(editor, 0);
      write(editor, ' MINE');
    });
    if (how === 'menu') await choose('Chapter actions', 'Merge with next chapter');
    else {
      const editor = await findEditor();
      place(editor, 1);
      write(editor, ' /merge');
      await userEvent.click(within(await screen.findByRole('listbox', { name: 'Commands' })).getByRole('option', { name: /Merge/ }));
      await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Merge' }));
    }
    expect(await screen.findByText('“Chương 2” is not saved, so nothing was done.', undefined, { timeout: 4000 })).toBeTruthy();
    expect(made(fetchMock, 'POST', '/merge-next')).toEqual([]);
    await userEvent.click(screen.getByRole('button', { name: 'Open chapter' }));
    expect(await screen.findByText('Của hai. MINE')).toBeTruthy();
  });
});

describe('text typed while the Chapter is rewritten', () => {
  async function merged(load: (view: ReturnType<typeof page>) => unknown) {
    const view = page();
    view.routes[`POST ${base}/merge-next`] = () => {
      rewrite(view.server, base, 'Một.', 'Hai.', 'Ba.', 'Của hai.');
      view.routes[base] = () => load(view);
      return 204;
    };
    await findEditor();
    await choose('Chapter actions', 'Merge with next chapter');
    return view;
  }

  it('stays on screen, with the reason and another try, when the reload fails', async () => {
    let fails = true;
    await merged((view) => (fails ? new Response(JSON.stringify({ error: 'disk busy' }), { status: 500 }) : (view.server.routes[base] as () => unknown)()));
    expect(await screen.findByText('The chapter could not be loaded: disk busy')).toBeTruthy();
    const editor = await findEditor();
    place(editor, 0);
    write(editor, ' MINE');
    await conflict();
    expect(screen.getByText('Một. MINE')).toBeTruthy();
    fails = false;
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(screen.queryByText(/could not be loaded/)).toBeNull());
    expect(screen.getByText('Một. MINE')).toBeTruthy();
  });

  it('ends in the conflict choice when the reload is slow', async () => {
    const slow = later();
    const view = await merged(() => slow.promise);
    await waitFor(() => expect(made(view.fetchMock, 'POST', '/merge-next')).toHaveLength(1));
    const editor = await findEditor();
    place(editor, 0);
    write(editor, ' MINE');
    await slow.answer(rewrite(view.server, base, 'Một.', 'Hai.', 'Ba.', 'Của hai.'));
    await conflict();
    expect(screen.getByText('Một. MINE')).toBeTruthy();
  });

  it('is not replaced by the other text while its own was still being kept', async () => {
    const keep = later();
    const view = page({ [`POST ${base}/versions`]: () => keep.promise });
    const editor = await findEditor();
    rewrite(view.server, base, 'Của người khác.');
    place(editor, 0);
    write(editor, ' MINE');
    await conflict();
    await userEvent.click(screen.getByRole('button', { name: 'Use the other text' }));
    await userEvent.click(screen.getByRole('button', { name: 'Use the other text' }));
    expect(made(view.fetchMock, 'POST', '/versions')).toHaveLength(1);
    write(editor, ' LATE');
    await keep.answer(204);
    expect(await screen.findByText('More was typed meanwhile, so choose again.')).toBeTruthy();
    expect(screen.getByText('Một. MINE LATE')).toBeTruthy();
    view.routes[`POST ${base}/versions`] = 204;
    await userEvent.click(screen.getByRole('button', { name: 'Use the other text' }));
    expect(await screen.findByText('Của người khác.')).toBeTruthy();
    expect(made(view.fetchMock, 'POST', '/versions').at(-1).paragraphs[0].text).toBe('Một. MINE LATE');
    await waitFor(() => expect(document.activeElement).toBe(screen.getByTestId('chapter-text')));
  });

  it('cannot be typed into a Chapter that an undo of the split is removing', async () => {
    const undo = later();
    page({ [`POST ${base}/split-at/undo`]: () => undo.promise }, { chapter: { undoSplit: true } });
    const editor = await findEditor();
    await userEvent.click(within((await screen.findByText('New chapter created.')).parentElement!).getByRole('button', { name: 'Undo' }));
    await waitFor(() => expect(editor.isEditable).toBe(false));
    expect(title().readOnly).toBe(true);
    expect(readAloud().disabled).toBe(true);
    await undo.answer(new Response(JSON.stringify({ error: 'changed since' }), { status: 409 }));
    await waitFor(() => expect(editor.isEditable).toBe(true));
  });
});

describe('a Chapter that cannot be saved', () => {
  const emptied = async () => {
    const editor = await findEditor();
    act(() => void editor.commands.clearContent(true));
  };

  it('does not stop narrating other Chapters, and is named by an action that needs it', async () => {
    const { fetchMock } = page();
    await unsavedSecond(emptied);
    await userEvent.click(narrateButton());
    await waitFor(() => expect(made(fetchMock, 'POST', '/narration')).toEqual([{ chapters: ['c1'] }]));
    await userEvent.click(narrateAll());
    expect(await screen.findByText('“Chương 2” is not saved, so nothing was done.')).toBeTruthy();
    await choose('Book actions', 'Publish');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(made(fetchMock, 'POST', '/narration')).toHaveLength(1);
  });

  it('stops nothing once it is excluded and empty', async () => {
    const { fetchMock } = page({}, { book: { chapters: [detail.chapters[0], stat('c2', 'Chương 2', { excluded: true })] } });
    await unsavedSecond(emptied);
    await userEvent.click(narrateAll());
    await waitFor(() => expect(made(fetchMock, 'POST', '/narration')).toEqual([{ chapters: [] }]));
    // Also an action on the whole Book.
    await choose('Book actions', 'Export');
    expect(await screen.findByRole('dialog')).toBeTruthy();
  });

  it('says so when its own narration is asked for', async () => {
    const { server, fetchMock } = page();
    const editor = await findEditor();
    server.down = true;
    place(editor, 0);
    write(editor, ' x');
    await userEvent.click(narrateButton());
    expect(await screen.findByText('“Chương 1” is not saved, so nothing was done.')).toBeTruthy();
    expect(made(fetchMock, 'POST', '/narration')).toEqual([]);
    server.down = false;
    await waitFor(() => expect(screen.queryByText(/so nothing was done/)).toBeNull(), { timeout: 6000 });
  }, 10_000);

  it.each(['Close all', 'Close others'])('asks before "%s" closes it', async (item) => {
    const { server } = page();
    await findEditor();
    await userEvent.dblClick(screen.getByRole('link', { name: 'Chương 2' }));
    await screen.findByText('Của hai.');
    await open('Chương 1');
    const editor = await findEditor();
    server.down = true;
    place(editor, 0);
    write(editor, ' x');
    await waitFor(() => expect(status()).toBe('Not saved. Trying again.'), { timeout: 4000 });
    fireEvent.contextMenu(screen.getByRole('tab', { name: /Chương 2/ }));
    await userEvent.click(await screen.findByRole('menuitem', { name: item }));
    expect(screen.getByRole('alertdialog')).toBeTruthy();
    expect(screen.getByText('Một. x')).toBeTruthy();
  });
});

describe('the title line', () => {
  const long = 'Chapter 4: the long heading that goes on and on because the author of this book liked long headings very much';
  const heading = [{ kind: 'heading', sentences: [{ id: 'h', text: long }] }, ...text('Hai.')];

  it('gives the whole heading back when Read title aloud is turned off and on', async () => {
    const short = `${long.slice(0, 70)}…`;
    const { server } = page({}, { chapter: { title: short, headingTitle: true, paragraphs: heading } });
    await findEditor();
    await userEvent.click(readAloud());
    expect(title().value).toBe(short);
    await saved();
    await userEvent.click(readAloud());
    expect(title().value).toBe(long);
    await saved();
    expect(server.texts()).toEqual([long, 'Hai.']);
  });

  it('never turns Read title aloud on by being emptied', async () => {
    const tail = { id: 'n1', title: 'Một câu dài…', excluded: false, headingTitle: false, version: '1', paragraphs: text('Một câu dài.') };
    const { fetchMock } = page(
      { [`POST ${base}/split-at`]: () => new Response(JSON.stringify({ id: 'n1' }), { status: 201 }), '/api/studio/books/b1/chapters/n1': tail },
      { book: { chapters: [detail.chapters[0], stat('n1', 'Một câu dài…'), detail.chapters[1]] } }
    );
    const editor = await findEditor();
    place(editor, 1, 0);
    write(editor, '/split');
    await userEvent.click(within(await screen.findByRole('listbox', { name: 'Commands' })).getByRole('option', { name: /Split chapter/ }));
    await waitFor(() => expect(document.activeElement).toBe(title()));
    await userEvent.clear(title());
    expect(readAloud().checked).toBe(false);
    act(() => title().blur());
    expect(title().value).toBe('Một câu dài…');
    expect(readAloud().checked).toBe(false);
    await userEvent.type(title(), 'x');
    expect(readAloud().checked).toBe(false);
    expect(made(fetchMock, 'PUT', '/n1/text')).toEqual([]);
  });

  it('does not take the word of an arrival after it was used', async () => {
    page({}, { path: { pathname: '/books/b1/chapters/c1', state: { split: true, arrived: true } } });
    await findEditor();
    await userEvent.type(title(), 'x');
    // The first arrival counts: a title typed now is read aloud.
    expect(readAloud().checked).toBe(true);
    await userEvent.click(readAloud());
    await saved();
    await open('Chương 2');
    await screen.findByText('Của hai.');
    // Back to the entry of the arrival.
    await historyGo(-1);
    await screen.findByText('Một.');
    await userEvent.type(title(), 'y');
    expect(readAloud().checked).toBe(false);
  });
});

describe('the commands and the handle', () => {
  it('splits before the first paragraph below a title that is read aloud', async () => {
    const paragraphs = [{ kind: 'heading', sentences: [{ id: 'h', text: 'Chương 1' }] }, ...text('Chương 2', 'Ba.')];
    page({}, { chapter: { headingTitle: true, paragraphs } });
    const editor = await findEditor();
    place(editor, 0, 0);
    write(editor, '/split');
    const list = within(await screen.findByRole('listbox', { name: 'Commands' }));
    expect(list.getByRole('option', { name: /Split chapter/ }).getAttribute('aria-disabled')).not.toBe('true');
  });

  it('keeps the handle on a paragraph that exists after the last one is deleted', async () => {
    page();
    const editor = await findEditor();
    place(editor, 0);
    fireEvent.mouseMove(editor.view.dom, { clientY: 5000 });
    await choose('Paragraph actions', 'Delete paragraph');
    expect(editor.state.doc.childCount).toBe(2);
    await choose('Paragraph actions', 'Delete paragraph');
    expect(editor.state.doc.childCount).toBe(1);
  });
});

describe('Find', () => {
  it('scrolls to a match when stepping or changing the pattern, not while the text is edited', async () => {
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    page();
    const editor = await findEditor();
    await userEvent.click(toolbar().getByRole('button', { name: /^Find/ }));
    await userEvent.type(screen.getByLabelText(/^Search paragraphs/), 'Ba');
    expect(scroll).toHaveBeenCalled();
    scroll.mockClear();
    place(editor, 0);
    act(() => void editor.commands.splitBlock());
    write(editor, 'mới');
    expect(scroll).not.toHaveBeenCalled();
    await userEvent.type(screen.getByLabelText(/^Search paragraphs/), '{Enter}');
    expect(scroll).toHaveBeenCalled();
    delete (Element.prototype as { scrollIntoView?: unknown }).scrollIntoView;
  });

  it('scrolls to a match in the title line', async () => {
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    page({}, { chapter: { headingTitle: true, paragraphs: [{ kind: 'heading', sentences: [{ id: 'h', text: 'Chương 1' }] }, ...text('Hai.')] } });
    await findEditor();
    await userEvent.click(toolbar().getByRole('button', { name: /^Find/ }));
    await userEvent.type(screen.getByLabelText(/^Search paragraphs/), 'Chương');
    expect(scroll.mock.instances).toContain(title());
    delete (Element.prototype as { scrollIntoView?: unknown }).scrollIntoView;
  });
});

describe('the drawer beside the page', () => {
  const report = { '/api/studio/books/b1/export/check': { chapters: 2, includeExcluded: false, warnings: [] } };
  const publishing = {
    '/api/studio/publish': { configured: true, target: 'phone' },
    '/api/studio/books/b1/publish': { state: 'none' },
    '/api/studio/books/b1/readiness': { ready: true, problems: [], warnings: [] },
    'POST /api/studio/books/b1/publish': { started: true },
  };

  async function typedBeside(tab: 'Export' | 'Publish', routes: Record<string, unknown>) {
    const view = page(routes);
    await findEditor();
    await choose('Book actions', tab);
    const editor = await findEditor();
    place(editor, 0);
    write(editor, ' FRESH');
    return view;
  }

  it('saves before Download, and does not download what cannot be saved', async () => {
    const { server } = await typedBeside('Export', report);
    const got: string[] = [];
    const listen = (e: MouseEvent) => {
      if (!e.defaultPrevented && (e.target as Element).closest('a[download]')) got.push(server.texts()[0]);
      e.preventDefault();
    };
    window.addEventListener('click', listen);
    const link = await screen.findByRole('link', { name: 'Download EPUB' });
    await userEvent.click(link);
    await waitFor(() => expect(got).toEqual(['Một. FRESH']));
    server.down = true;
    const editor = await findEditor();
    write(editor, ' MORE');
    await userEvent.click(link);
    expect(await screen.findByText('“Chương 1” is not saved, so nothing was done.')).toBeTruthy();
    expect(got).toHaveLength(1);
    window.removeEventListener('click', listen);
  });

  it('saves before Publish, and does not publish what cannot be saved', async () => {
    const { server, fetchMock } = await typedBeside('Publish', publishing);
    const button = await screen.findByRole('button', { name: 'Publish' });
    await waitFor(() => expect((button as HTMLButtonElement).disabled).toBe(false));
    server.down = true;
    await userEvent.click(button);
    expect(await screen.findByText('“Chương 1” is not saved, so nothing was done.')).toBeTruthy();
    expect(made(fetchMock, 'POST', '/publish')).toEqual([]);
    server.down = false;
    await userEvent.click(button);
    await waitFor(() => expect(made(fetchMock, 'POST', '/publish')).toHaveLength(1));
    expect(server.texts()[0]).toBe('Một. FRESH');
  });

  it('saves when its tab changes', async () => {
    const { server } = await typedBeside('Export', { ...report, ...publishing });
    expect(server.calls).toEqual([]);
    await userEvent.click(screen.getByRole('tab', { name: 'Publish' }));
    await waitFor(() => expect(server.calls).toHaveLength(1), { timeout: 500 });
  });
});

describe('narrating again', () => {
  it('reuses the finished passages of a Chapter the save made Outdated', async () => {
    let stale = () => false;
    const view = page({ '/api/studio/books/b1/narration': () => ({ job: null, chapters: [{ id: 'c1', state: stale() ? 'stale' : 'ready', parts: 1 }] }) });
    stale = () => view.server.calls.length > 0;
    const editor = await findEditor();
    await waitFor(() => expect(narrateButton().textContent).toContain('again'));
    place(editor, 0);
    write(editor, ' x');
    await userEvent.click(narrateButton());
    await waitFor(() => expect(made(view.fetchMock, 'POST', '/narration')).toEqual([{ chapters: ['c1'] }]));
  });
});

describe('the Versions', () => {
  const list = { [`${base}/versions`]: [{ n: 2, time: '2026-07-24T10:00:00Z', title: 'Mới' }, { n: 1, time: '2026-07-23T10:00:00Z', title: 'Cũ' }] };
  const versions = () => within(screen.getByRole('region', { name: 'Versions' }));

  it('closes back to the text when it was opened directly', async () => {
    window.history.replaceState({ idx: 0 }, '');
    page(list, { path: { pathname: '/books/b1/chapters/c1', state: { versions: true } } });
    await userEvent.click(await screen.findByRole('button', { name: 'Back to the text' }));
    await waitFor(() => expect(screen.queryByRole('region', { name: 'Versions' })).toBeNull());
  });

  it('shows no failure of a choice that was given up, and leaves the find key to the browser', async () => {
    const slow = later();
    page({ ...list, [`${base}/versions/1`]: () => slow.promise, [`${base}/versions/2`]: { n: 2, time: '2026-07-24T10:00:00Z', title: 'Mới', paragraphs: text('Một.') } });
    await findEditor();
    await choose('Chapter actions', 'Versions');
    await screen.findByRole('region', { name: 'Versions' });
    await userEvent.click(await versions().findByRole('button', { name: /Cũ/ }));
    await userEvent.click(versions().getByRole('button', { name: /Mới/ }));
    await versions().findByRole('button', { name: 'Restore' });
    await slow.answer(new Response(JSON.stringify({ error: 'gone' }), { status: 500 }));
    expect(versions().queryByRole('alert')).toBeNull();
    const find = new KeyboardEvent('keydown', { key: 'f', ctrlKey: true, bubbles: true, cancelable: true });
    act(() => void versions().getByRole('button', { name: 'Back to the text' }).dispatchEvent(find));
    expect(find.defaultPrevented).toBe(false);
  });

  it('compares with the text as it was saved', async () => {
    page({ ...list, [`${base}/versions/1`]: { n: 1, time: '2026-07-23T10:00:00Z', title: 'Cũ', paragraphs: text('Một.', 'Hai.', 'Ba.') } });
    const editor = await findEditor();
    place(editor, 0);
    write(editor, '  ');
    await choose('Chapter actions', 'Versions');
    await screen.findByRole('region', { name: 'Versions' });
    await userEvent.click(await versions().findByRole('button', { name: /Cũ/ }));
    await versions().findByRole('button', { name: 'Restore' });
    expect(versions().getByRole('button', { name: 'Restore' }).closest('.grid')!.querySelectorAll('[data-changed]')).toHaveLength(0);
  });
});

describe('the keyboard after a button that goes away', () => {
  it('stays in the page after Leave out in the note on an empty Chapter', async () => {
    page({ 'PUT /api/studio/books/b1/chapters/excluded': 204, 'POST /api/studio/books/b1/chapters/excluded': 204 });
    const editor = await findEditor();
    act(() => void editor.commands.clearContent(true));
    await userEvent.click(await screen.findByRole('button', { name: 'Leave out' }, { timeout: 4000 }));
    expect(document.activeElement).toBe(screen.getByTestId('chapter-text'));
  });
});


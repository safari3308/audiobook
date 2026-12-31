// "Saved" means the server has the text on the page; a refused or failed action leaves a page that can go on.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, renderHook, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { lazy, Suspense } from 'react';
import { I18nProvider } from '@lingui/react';
import { i18n } from '@lingui/core';
import { LoadBoundary } from '../components/LoadBoundary';
import { useAsync } from '../hooks/useAsync';
import { useChapterDraft } from '../hooks/useChapterDraft';
import { useNarration } from '../hooks/useNarration';
import { activateLocale } from '../i18n';
import { rememberFind } from '../lib/chapterSearch';
import { markOf, resetSavers } from '../lib/saver';
import { chapterServer, findEditor, place, write } from '../test/editor';
import { routeFetch } from '../test/helpers';
import { choose, renderStudio } from '../test/studio';

const stat = (id: string, title: string, extra = {}) => ({ id, title, excluded: false, paragraphCount: 3, characterCount: 100, ...extra });
const detail = {
  id: 'b1', title: 'Dế Mèn', author: 'Tô Hoài', language: 'vi', sourceFormat: 'txt', sourceFileName: 'a.txt', hasCover: false,
  voice: 'v', speed: 1, chapterCount: 2, createdAt: '2026-07-24T10:00:00Z', updatedAt: '2026-07-24T10:00:00Z', contributors: [], credits: '',
  chapters: [stat('c1', 'Chương 1'), stat('c2', 'Chương 2')],
};
const text = (...texts: string[]) => texts.map((t) => ({ kind: 'text' as const, sentences: [{ id: t, text: t }] }));
const tts = { reachable: true, ffmpeg: true, voices: [{ id: 'v', name: 'v', gender: 'male', description: '', languages: ['vi'] }] };
const base = '/api/studio/books/b1/chapters/c1';
const other = '/api/studio/books/b1/chapters/c2';
const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status });

beforeEach(() => {
  activateLocale('en');
  sessionStorage.clear();
  localStorage.clear();
  rememberFind('b1', { pattern: '', open: false });
  window.history.replaceState(null, '');
});
afterEach(() => vi.unstubAllGlobals());

function page(routes: Record<string, unknown> = {}, chapter: Record<string, unknown> = {}) {
  const server = chapterServer(base, { id: 'c1', title: 'Chương 1', paragraphs: text('Một.', 'Hai.', 'Ba.'), ...chapter });
  const table: Record<string, unknown> = {
    '/api/studio/tts?lang=vi': tts,
    '/api/studio/books/b1/narration': { job: null, chapters: [] },
    '/api/studio/books/b1': detail,
    'POST /api/studio/books/b1/scan': { chapters: [], first: { id: '', heading: '' } },
    [other]: { id: 'c2', title: 'Chương 2', excluded: false, headingTitle: false, version: '1', paragraphs: text('Của hai.') },
    ...server.routes,
    ...routes,
  };
  const fetchMock = routeFetch(table);
  renderStudio('/books/b1/chapters/c1');
  return { server, fetchMock, routes: table };
}

const made = (fetchMock: ReturnType<typeof routeFetch>, method: string, end: string) =>
  fetchMock.mock.calls.filter(([u, i]) => (i?.method ?? 'GET') === method && String(u).endsWith(end)).map(([, i]) => (i?.body ? JSON.parse(String(i.body)) : null));
const toolbar = () => within(screen.getByRole('toolbar', { name: 'Chapter' }));
const status = () => toolbar().getByRole('status').textContent;
const saved = () => waitFor(() => expect(status()).toBe('Saved'), { timeout: 4000 });
const later = () => {
  let answer: (value: unknown) => void = () => {};
  const promise = new Promise((resolve) => (answer = resolve));
  return { promise, answer: (value: unknown) => act(async () => answer(value)) };
};
/** The server's Chapter after something else rewrote it. */
const rewrite = (server: ReturnType<typeof chapterServer>, ...texts: string[]) => {
  const put = server.routes[`PUT ${base}/text`] as (init: RequestInit) => unknown;
  const now = (server.routes[base] as () => { version: string; title: string })();
  put({ body: JSON.stringify({ base: now.version, title: now.title, readAloud: false, paragraphs: texts.map((t) => ({ kind: 'text', text: t })) }) });
};
const split = async (block: number) => {
  const editor = await findEditor();
  place(editor, block, 0);
  write(editor, '/split');
  await userEvent.click(within(await screen.findByRole('listbox', { name: 'Commands' })).getByRole('option', { name: /Split chapter/ }));
  return editor;
};

describe('a load that fails after a good one', () => {
  it('keeps the Book and its editor, says so, and recovers', async () => {
    const { routes } = page();
    const editor = await findEditor();
    routes['/api/studio/books/b1'] = () => json(500, { error: 'restarting' });
    place(editor, 0);
    write(editor, ' Thêm.');
    expect(await screen.findByText('The book could not be loaded again: restarting', undefined, { timeout: 5000 })).toBeTruthy();
    expect(screen.getByText('Một. Thêm.')).toBeTruthy();
    routes['/api/studio/books/b1'] = detail;
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(screen.queryByText(/could not be loaded again/)).toBeNull());
  });

  it('tries again by itself', async () => {
    const { routes } = page();
    const editor = await findEditor();
    routes['/api/studio/books/b1'] = () => json(500, { error: 'restarting' });
    place(editor, 0);
    write(editor, ' Thêm.');
    await screen.findByText(/could not be loaded again/, undefined, { timeout: 5000 });
    routes['/api/studio/books/b1'] = detail;
    await waitFor(() => expect(screen.queryByText(/could not be loaded again/)).toBeNull(), { timeout: 6000 });
  }, 20_000);

  it('never answers the data of another key, and keeps data only when asked to', async () => {
    let fail = false;
    const load = (key: string) => async () => {
      if (fail) throw new Error('down');
      return key;
    };
    const view = renderHook(({ id, keep }) => useAsync(load(id), id, { keep }), { initialProps: { id: 'a', keep: true } });
    await waitFor(() => expect(view.result.current).toMatchObject({ status: 'ready', data: 'a' }));
    fail = true;
    act(() => view.result.current.reload());
    await waitFor(() => expect(view.result.current).toMatchObject({ status: 'ready', data: 'a', failure: 'down' }));
    view.rerender({ id: 'b', keep: true });
    expect(view.result.current.status).toBe('loading');
    await waitFor(() => expect(view.result.current.status).toBe('error'));
    fail = false;
    view.rerender({ id: 'c', keep: false });
    await waitFor(() => expect(view.result.current).toMatchObject({ status: 'ready', data: 'c' }));
    fail = true;
    act(() => view.result.current.reload());
    await waitFor(() => expect(view.result.current.status).toBe('error'));
  });

  it('asks for the narration again after a failed reload', async () => {
    let fail = false;
    const fetchMock = routeFetch({ '/api/studio/books/b1/narration': () => (fail ? json(500, { error: 'down' }) : { job: null, chapters: [] }) });
    const view = renderHook(() => useNarration('b1'));
    await waitFor(() => expect(view.result.current.status).toBe('ready'));
    fail = true;
    act(() => view.result.current.reload());
    await waitFor(() => expect(view.result.current).toMatchObject({ failure: 'down' }));
    fail = false;
    await waitFor(() => expect(view.result.current).not.toHaveProperty('failure'), { timeout: 4000 });
    expect(fetchMock.mock.calls.length).toBeGreaterThan(2);
  });
});

describe('a part of the page whose code cannot be loaded', () => {
  it('says so and offers to reload, and the rest stays', async () => {
    const Broken = lazy(() => Promise.reject(new Error('no chunk')));
    const quiet = vi.spyOn(console, 'error').mockImplementation(() => {});
    const reload = vi.fn();
    vi.stubGlobal('location', { ...window.location, reload });
    render(
      <I18nProvider i18n={i18n}>
        <p>Chapters</p>
        <LoadBoundary>
          <Suspense fallback={null}>
            <Broken />
          </Suspense>
        </LoadBoundary>
      </I18nProvider>
    );
    expect(await screen.findByText('This part of the page could not be loaded.')).toBeTruthy();
    expect(screen.getByText('Chapters')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Reload the page' }));
    expect(reload).toHaveBeenCalled();
    quiet.mockRestore();
  });
});

describe('an action the server refuses because the Chapter changed', () => {
  it('shows the new text after a refused split, so that trying again works', async () => {
    const { server, fetchMock } = page({ [`POST ${base}/split-at`]: () => json(409, { error: 'the text changed; try again' }) });
    await findEditor();
    rewrite(server, 'Một.', 'Từ nơi khác.');
    await split(1);
    expect(await screen.findByText('Từ nơi khác.')).toBeTruthy();
    expect(screen.getByRole('alert').textContent).toBe('the text changed; try again');
    await split(1);
    await waitFor(() => expect(made(fetchMock, 'POST', '/split-at').map((p) => p.base)).toEqual(['1', '2']));
  });

  it('loads the text after a refused restore, with the reason beside the Versions', async () => {
    const versions = {
      [`${base}/versions`]: [{ n: 1, time: '2026-07-23T10:00:00Z', title: 'Cũ' }],
      [`${base}/versions/1`]: { n: 1, time: '2026-07-23T10:00:00Z', title: 'Cũ', paragraphs: text('Xưa.') },
    };
    const { server, fetchMock } = page({ ...versions, [`POST ${base}/versions/1/restore`]: () => json(409, { error: 'changed meanwhile' }) });
    await findEditor();
    rewrite(server, 'Từ nơi khác.');
    const restore = async () => {
      const view = within(await screen.findByRole('region', { name: 'Versions' }));
      await userEvent.click(await view.findByRole('button', { name: /Cũ/ }));
      await userEvent.click(await view.findByRole('button', { name: 'Restore' }));
    };
    await choose('Chapter actions', 'Versions');
    await restore();
    await screen.findByText('Từ nơi khác.');
    expect(within(screen.getByRole('region', { name: 'Versions' })).getByRole('alert').textContent).toBe('changed meanwhile');
    await restore();
    await waitFor(() => expect(made(fetchMock, 'POST', '/restore').map((p) => p.base)).toEqual(['1', '2']));
  });

  it('asks for the list of Versions only once around a restore', async () => {
    const restored = { id: 'c1', title: 'Cũ', excluded: false, headingTitle: false, version: '9', paragraphs: text('Xưa.') };
    const { fetchMock } = page({
      [`${base}/versions`]: [{ n: 1, time: '2026-07-23T10:00:00Z', title: 'Cũ' }],
      [`${base}/versions/1`]: { n: 1, time: '2026-07-23T10:00:00Z', title: 'Cũ', paragraphs: text('Xưa.') },
      [`POST ${base}/versions/1/restore`]: restored,
    });
    await findEditor();
    await choose('Chapter actions', 'Versions');
    const view = within(await screen.findByRole('region', { name: 'Versions' }));
    await userEvent.click(await view.findByRole('button', { name: /Cũ/ }));
    await userEvent.click(await view.findByRole('button', { name: 'Restore' }));
    await screen.findByText('Xưa.');
    await waitFor(() => expect(screen.queryByRole('region', { name: 'Versions' })).toBeNull());
    expect(made(fetchMock, 'GET', '/versions')).toHaveLength(1);
  });
});

describe('a conflict', () => {
  it('shows the other text as it is when it is chosen, and takes one choice at a time', async () => {
    const slow = later();
    const { server, fetchMock } = page({ [`POST ${base}/versions`]: () => slow.promise });
    const editor = await findEditor();
    rewrite(server, 'Lần một.');
    place(editor, 0);
    write(editor, ' Của tôi.');
    await screen.findByText(/was changed somewhere else/, undefined, { timeout: 4000 });
    rewrite(server, 'Lần hai.');
    await userEvent.click(screen.getByRole('button', { name: 'Use the other text' }));
    const mine = screen.getByRole('button', { name: 'Keep mine' });
    expect(mine.getAttribute('aria-disabled')).toBe('true');
    const sent = made(fetchMock, 'PUT', '/text').length;
    await userEvent.click(mine);
    expect(made(fetchMock, 'PUT', '/text')).toHaveLength(sent);
    await slow.answer(204);
    expect(await screen.findByText('Lần hai.')).toBeTruthy();
    expect(screen.queryByText('Lần một.')).toBeNull();
  });
});

describe('a split', () => {
  const tail = { id: 'n1', title: 'Hai.', excluded: false, headingTitle: false, version: '1', undoSplit: true, splitFrom: 'c1', paragraphs: text('Hai.', 'Ba.') };
  const routes = {
    [`POST ${base}/split-at`]: () => json(201, { id: 'n1', title: 'Hai.' }),
    '/api/studio/books/b1/chapters/n1': tail,
    [`POST ${base.replace('c1', 'n1')}/split-at/undo`]: 204,
  };

  it.each(['is not loaded yet', 'could not be loaded'])('can be undone when the list of Chapters %s', async (how) => {
    const { fetchMock, routes: table } = page(routes);
    await findEditor();
    // The list asked for after the split never answers, or fails: it does not have the new Chapter.
    table['/api/studio/books/b1'] = how === 'is not loaded yet' ? () => new Promise(() => {}) : () => json(500, { error: 'down' });
    await split(1);
    const note = (await screen.findByText('New chapter created.')).parentElement!;
    await userEvent.click(within(note).getByRole('button', { name: 'Undo' }));
    await waitFor(() => expect(made(fetchMock, 'POST', '/split-at/undo')).toHaveLength(1));
    expect(await screen.findByText('Một.')).toBeTruthy();
    expect(screen.getByRole('textbox', { name: 'Chapter title' })).toHaveProperty('value', 'Chương 1');
  });

  it('cuts nothing when the text changed while it was saved', async () => {
    const slow = later();
    const { server, fetchMock, routes: table } = page(routes);
    const put = server.routes[`PUT ${base}/text`] as (init: RequestInit) => unknown;
    let held = true;
    table[`PUT ${base}/text`] = async (init: RequestInit) => {
      if (held) await slow.promise;
      return put(init);
    };
    const editor = await findEditor();
    place(editor, 2);
    write(editor, ' Bốn.');
    await split(1);
    act(() => void editor.commands.insertContentAt(0, { type: 'paragraph', content: [{ type: 'text', text: 'Chen vào.' }] }));
    held = false;
    await slow.answer(null);
    expect(await screen.findByText('The text changed while it was saved, so nothing was split. Try again.', undefined, { timeout: 4000 })).toBeTruthy();
    expect(made(fetchMock, 'POST', '/split-at')).toEqual([]);
  });
});

describe('a Chapter that is read-only', () => {
  it('takes no change from the paragraph handle or its commands', async () => {
    const slow = later();
    const { fetchMock } = page({ [`DELETE ${base}`]: () => slow.promise });
    const editor = await findEditor();
    place(editor, 1);
    await choose('Chapter actions', 'Delete Chapter');
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Delete Chapter' }));
    await waitFor(() => expect(editor.isEditable).toBe(false));
    expect(screen.queryByRole('button', { name: 'Paragraph actions' })).toBeNull();
    act(() => void editor.commands.insertContent('x'));
    await new Promise((r) => setTimeout(r, 1300));
    expect(made(fetchMock, 'PUT', '/text')).toEqual([]);
  });
});

describe('Find in a long Chapter', () => {
  it('looks at the text before a match only once a render', async () => {
    const paragraphs = text(...Array.from({ length: 400 }, (_, i) => `Đoạn ${i}.`));
    page({}, { paragraphs });
    // Spec 042 opens 400-paragraph chapters in Fast View; opt in to the full editor to test Tiptap find performance.
    await userEvent.click(await screen.findByRole('button', { name: 'Open full editor' }));
    const editor = await findEditor();
    await userEvent.click(toolbar().getByRole('button', { name: 'Find in chapter' }));
    await userEvent.type(screen.getByRole('searchbox', { name: 'Search paragraphs (regular expression)' }), 'Đoạn');
    expect(screen.getByRole('button', { name: 'Split at all matches (399)' })).toBeTruthy();
    const normalize = vi.spyOn(String.prototype, 'normalize');
    place(editor, 0);
    write(editor, 'x');
    expect(normalize.mock.calls.length).toBeLessThan(2000);
    normalize.mockRestore();
  });
});

describe('Chapter Check', () => {
  it('searches again after a save that leaves the list of Chapters as it was', async () => {
    const { fetchMock } = page();
    const editor = await findEditor();
    await choose('Book actions', 'Chapter numbers');
    await screen.findByRole('region', { name: 'Chapter numbers' });
    await waitFor(() => expect(made(fetchMock, 'POST', '/scan').length).toBeGreaterThan(0), { timeout: 3000 });
    await new Promise((r) => setTimeout(r, 600));
    const before = made(fetchMock, 'POST', '/scan').length;
    act(() => void editor.commands.insertContentAt(1, 'x'));
    await waitFor(() => expect(made(fetchMock, 'POST', '/scan').length).toBeGreaterThan(before), { timeout: 4000 });
  }, 15_000);
});

describe('the message about a Chapter that is not saved', () => {
  it('goes when the change is taken back', async () => {
    const { server } = page();
    const editor = await findEditor();
    server.down = true;
    place(editor, 0);
    write(editor, ' x');
    await choose('Book actions', 'Export');
    expect(await screen.findByText('“Chương 1” is not saved, so nothing was done.', undefined, { timeout: 4000 })).toBeTruthy();
    // Clicking the Chapter on screen leaves nothing, so nothing is asked.
    await userEvent.click(screen.getByRole('link', { name: 'Chương 1' }));
    expect(screen.queryByRole('alertdialog')).toBeNull();
    server.down = false;
    await saved();
    await waitFor(() => expect(screen.queryByText(/is not saved, so nothing was done/)).toBeNull());
  });
});

describe('a click repeated while the text is saved', () => {
  const report = { includeExcluded: false, chapters: 2, warnings: [] };

  it('downloads once', async () => {
    const { fetchMock, routes: table, server } = page({ '/api/studio/books/b1/export/check': report });
    const editor = await findEditor();
    await choose('Book actions', 'Export');
    const link = await screen.findByRole('link', { name: 'Download EPUB' });
    const slow = later();
    const put = server.routes[`PUT ${base}/text`] as (init: RequestInit) => unknown;
    table[`PUT ${base}/text`] = async (init: RequestInit) => (await slow.promise, put(init));
    const downloads = vi.fn();
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(downloads);
    place(editor, 0);
    write(editor, ' x');
    fireEvent.click(link);
    fireEvent.click(link);
    await slow.answer(null);
    await waitFor(() => expect(downloads).toHaveBeenCalled());
    await new Promise((r) => setTimeout(r, 100));
    expect(downloads).toHaveBeenCalledTimes(1);
    expect(made(fetchMock, 'PUT', '/text')).toHaveLength(1);
    click.mockRestore();
  });

  it('publishes once', async () => {
    const { fetchMock, routes: table, server } = page({
      '/api/studio/publish': { configured: true, target: 'books.example.com' },
      '/api/studio/books/b1/publish': { running: false, ready: { included: 2, notReady: [], overLimit: '' } },
      'POST /api/studio/books/b1/publish': 202,
    });
    const editor = await findEditor();
    await choose('Book actions', 'Publish');
    const button = await screen.findByRole('button', { name: 'Publish' });
    await waitFor(() => expect((button as HTMLButtonElement).disabled).toBe(false));
    const slow = later();
    const put = server.routes[`PUT ${base}/text`] as (init: RequestInit) => unknown;
    table[`PUT ${base}/text`] = async (init: RequestInit) => (await slow.promise, put(init));
    place(editor, 0);
    write(editor, ' x');
    fireEvent.click(button);
    fireEvent.click(button);
    await slow.answer(null);
    await waitFor(() => expect(made(fetchMock, 'POST', '/publish').length).toBeGreaterThan(0));
    await new Promise((r) => setTimeout(r, 100));
    expect(made(fetchMock, 'POST', '/publish')).toHaveLength(1);
  });
});

describe('an answer older than what was saved', () => {
  it('is not shown: the Chapter is loaded again', async () => {
    resetSavers();
    const server = chapterServer(base, { id: 'c1', title: 'Chương 1', paragraphs: text('Một.') });
    routeFetch(server.routes);
    const view = renderHook(() => useChapterDraft('b1', 'c1'));
    await waitFor(() => expect(view.result.current.saver).toBeTruthy());
    const saver = view.result.current.saver!;
    const older = saver.chapter;
    const mark = markOf('b1', 'c1');
    act(() => saver.edit({ ...saver.draft, paragraphs: [{ kind: 'text', text: 'Mới.' }] }));
    await act(async () => void (await saver.flush()));
    act(() => view.result.current.show(older, false, mark));
    await waitFor(() => expect(view.result.current.saver!.draft.paragraphs[0].text).toBe('Mới.'));
    resetSavers();
  });
});

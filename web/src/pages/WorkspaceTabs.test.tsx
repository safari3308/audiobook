import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Route, Routes, useLocation } from 'react-router-dom';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { choose } from '../test/studio';
import { BookPage } from './BookPage';
import { ChapterPage } from './ChapterPage';
import { PreviewPage } from './PreviewPage';

const N = 14;
const ids = Array.from({ length: N }, (_, i) => `c${i + 1}`);
const book = {
  id: 'b1', title: 'Dế Mèn', author: 'Tô Hoài', language: 'vi', voice: '', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: false, chapterCount: N, createdAt: '', updatedAt: '1',
  chapters: ids.map((id, i) => ({ id, title: `Chapter ${i + 1}`, excluded: id === 'c4', paragraphCount: 1, characterCount: 10 + i })),
};
const chapterBody = (id: string) => ({
  id, title: book.chapters.find((c) => c.id === id)!.title, excluded: id === 'c4',
  paragraphs: [{ kind: 'text', sentences: [{ id: `${id}-s1`, text: `Text of ${id}.` }] }],
});
const none = { state: 'none', durationSeconds: 0, parts: [], sentences: [] };

function routes(extra: Record<string, unknown> = {}) {
  const table: Record<string, unknown> = {
    '/api/studio/books/b1': book,
    '/api/studio/books/b1/narration': { job: null, chapters: [] },
    '/api/studio/tts?lang=vi': { reachable: true, ffmpeg: true, voices: [] },
    ...extra,
  };
  for (const id of ids) {
    table[`/api/studio/books/b1/chapters/${id}`] = chapterBody(id);
    table[`/api/studio/books/b1/chapters/${id}/preview`] = none;
  }
  return routeFetch(table);
}

let here = '';
function Where() {
  here = useLocation().pathname;
  return null;
}
function app(route: string) {
  return renderWithProviders(
    <>
      <Where />
      <Routes>
        <Route path="books/:id" element={<BookPage />}>
          <Route path="chapters/:cid" element={<ChapterPage />} />
          <Route path="preview/:cid" element={<PreviewPage />} />
        </Route>
      </Routes>
    </>,
    route
  );
}
const tabs = () => screen.queryAllByRole('tab').filter((t) => t.id.startsWith('editor-tab-'));
const names = () => tabs().map((t) => t.textContent);
const row = (n: number) => screen.getByRole('link', { name: `Chapter ${n}` });
const stored = () => JSON.parse(localStorage.getItem('audiobook.studio.layout.b1') ?? 'null');

beforeEach(() => {
  activateLocale('en');
  vi.stubGlobal('caches', undefined);
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(() => vi.unstubAllGlobals());

describe('workspace tabs', () => {
  it('opens a Chapter from a URL as the active tab, and a single click replaces the transient tab', async () => {
    routes();
    app('/books/b1/chapters/c2');
    expect(await screen.findByText('Text of c2.')).toBeTruthy();
    await waitFor(() => expect(names()).toEqual(['Chapter 2']));
    expect(tabs()[0].getAttribute('aria-selected')).toBe('true');
    expect(tabs()[0].className).toContain('italic');

    await userEvent.click(row(3));
    expect(await screen.findByText('Text of c3.')).toBeTruthy();
    expect(names()).toEqual(['Chapter 3']);
    expect(here).toBe('/books/b1/chapters/c3');
    await userEvent.click(row(5));
    await userEvent.click(row(6));
    expect(names()).toEqual(['Chapter 6']);
  });

  it('a double click pins the tab and the next single click opens another one', async () => {
    routes();
    app('/books/b1/chapters/c1');
    await screen.findByText('Text of c1.');
    await userEvent.dblClick(row(2));
    await userEvent.click(row(3));
    expect(await screen.findByText('Text of c3.')).toBeTruthy();
    expect(names()).toEqual(['Chapter 2', 'Chapter 3']);
    expect(tabs()[0].className).not.toContain('italic');
    expect(stored().tabs.map((t: { pinned: boolean }) => t.pinned)).toEqual([true, false]);
  });

  it('keeps 12 pinned tabs at most and says so instead of failing', async () => {
    routes();
    app('/books/b1/chapters/c1');
    await screen.findByText('Text of c1.');
    for (let n = 1; n <= 13; n++) await userEvent.dblClick(row(n));
    expect(tabs()).toHaveLength(12);
    expect(screen.getByText(/Every open tab is pinned/)).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(here).toBe('/books/b1/chapters/c12');
  });

  it('opens a Preview tab for the same Chapter and reuses it', async () => {
    routes();
    app('/books/b1/chapters/c2');
    await screen.findByText('Text of c2.');
    await choose('Chapter actions', 'Preview');
    await waitFor(() => expect(here).toBe('/books/b1/preview/c2'));
    expect(names()).toEqual(['Chapter 2', 'Preview: Chapter 2']);
    await userEvent.click(screen.getByRole('tab', { name: 'Chapter 2' }));
    await waitFor(() => expect(here).toBe('/books/b1/chapters/c2'));
    await choose('Chapter actions', 'Preview');
    expect(names()).toHaveLength(2);
  });

  it('closing the active tab activates its right neighbour, else the left, and the last one shows the empty state', async () => {
    routes();
    app('/books/b1/chapters/c1');
    await screen.findByText('Text of c1.');
    for (const n of [1, 2, 3]) await userEvent.dblClick(row(n));
    await userEvent.click(screen.getByRole('tab', { name: 'Chapter 2' }));
    await userEvent.click(screen.getByRole('button', { name: 'Close Chapter 2' }));
    await waitFor(() => expect(here).toBe('/books/b1/chapters/c3'));
    await userEvent.click(screen.getByRole('button', { name: 'Close Chapter 3' }));
    await waitFor(() => expect(here).toBe('/books/b1/chapters/c1'));
    await userEvent.click(screen.getByRole('button', { name: 'Close Chapter 1' }));
    await waitFor(() => expect(here).toBe('/books/b1'));
    expect(tabs()).toHaveLength(0);
    expect(screen.getByText('Select a chapter to read and edit it.')).toBeTruthy();
    expect(stored().tabs).toEqual([]);
  });

  it('switches with Alt+Left/Right and closes with Alt+W', async () => {
    routes();
    app('/books/b1/chapters/c1');
    await screen.findByText('Text of c1.');
    for (const n of [1, 2, 3]) await userEvent.dblClick(row(n));
    await userEvent.keyboard('{Alt>}{ArrowLeft}{/Alt}');
    await waitFor(() => expect(here).toBe('/books/b1/chapters/c2'));
    await userEvent.keyboard('{Alt>}{ArrowRight}{ArrowRight}{/Alt}');
    await waitFor(() => expect(here).toBe('/books/b1/chapters/c1')); // wraps around
    await userEvent.keyboard('{Alt>}w{/Alt}');
    await waitFor(() => expect(names()).toEqual(['Chapter 2', 'Chapter 3']));
    expect(here).toBe('/books/b1/chapters/c2');
  });

  it('offers Close others, Close all, Pin and Unpin in the context menu', async () => {
    routes();
    app('/books/b1/chapters/c1');
    await screen.findByText('Text of c1.');
    for (const n of [1, 2, 3]) await userEvent.dblClick(row(n));
    await userEvent.pointer({ keys: '[MouseRight]', target: screen.getByRole('tab', { name: 'Chapter 2' }) });
    await userEvent.click(screen.getByRole('menuitem', { name: 'Unpin' }));
    expect(screen.getByRole('tab', { name: 'Chapter 2' }).className).toContain('italic');
    await userEvent.pointer({ keys: '[MouseRight]', target: screen.getByRole('tab', { name: 'Chapter 2' }) });
    await userEvent.click(screen.getByRole('menuitem', { name: 'Pin' }));
    await userEvent.pointer({ keys: '[MouseRight]', target: screen.getByRole('tab', { name: 'Chapter 1' }) });
    await userEvent.click(screen.getByRole('menuitem', { name: 'Close others' }));
    await waitFor(() => expect(here).toBe('/books/b1/chapters/c1'));
    expect(names()).toEqual(['Chapter 1']);
    await userEvent.pointer({ keys: '[MouseRight]', target: screen.getByRole('tab', { name: 'Chapter 1' }) });
    await userEvent.click(screen.getByRole('menuitem', { name: 'Close all' }));
    await waitFor(() => expect(here).toBe('/books/b1'));
    expect(tabs()).toHaveLength(0);
  });

  it('the first edit of a Chapter pins its tab', async () => {
    routes({ 'PATCH /api/studio/books/b1/chapters': 204 });
    app('/books/b1/chapters/c2');
    await screen.findByText('Text of c2.');
    await waitFor(() => expect(names()).toEqual(['Chapter 2']));
    expect(tabs()[0].className).toContain('italic');
    await choose('Chapter actions', 'Set to Leave out');
    await waitFor(() => expect(tabs()[0].className).not.toContain('italic'));
  });

  it('dims the tab of an excluded Chapter', async () => {
    routes();
    app('/books/b1/chapters/c4');
    await screen.findByText('Text of c4.');
    await waitFor(() => expect(tabs()).toHaveLength(1));
    expect(tabs()[0].parentElement!.className).toContain('opacity-60');
  });

  it('restores the remembered tabs on reload, dropping Chapters that no longer exist', async () => {
    localStorage.setItem(
      'audiobook.studio.layout.b1',
      JSON.stringify({
        tabs: [
          { kind: 'chapter', chapterId: 'c1', pinned: true },
          { kind: 'chapter', chapterId: 'gone', pinned: true },
          { kind: 'preview', chapterId: 'c5', pinned: false },
        ],
        activeKey: 'chapter:gone',
        inspector: 'publish', // written by an earlier version: ignored
      })
    );
    routes();
    app('/books/b1/chapters/c7');
    await screen.findByText('Text of c7.');
    await waitFor(() => expect(names()).toEqual(['Chapter 1', 'Preview: Chapter 5', 'Chapter 7']));
    expect(screen.getByRole('tab', { name: 'Chapter 7' }).getAttribute('aria-selected')).toBe('true');
    expect(screen.queryByRole('dialog')).toBeNull(); // the drawer is always closed when a Book opens
  });

  it('keeps the remembered tabs but opens none when the Book is opened without a Chapter', async () => {
    localStorage.setItem(
      'audiobook.studio.layout.b1',
      JSON.stringify({ tabs: [{ kind: 'chapter', chapterId: 'c3', pinned: true }, { kind: 'chapter', chapterId: 'gone', pinned: true }], activeKey: 'chapter:gone' })
    );
    routes();
    app('/books/b1');
    await waitFor(() => expect(names()).toEqual(['Chapter 3']));
    expect(here).toBe('/books/b1');
    expect(tabs()[0].getAttribute('aria-selected')).toBe('false');
    expect(screen.getByText('Select a chapter to read and edit it.')).toBeTruthy();
    await waitFor(() => expect(stored().activeKey).toBeNull());
  });

  it('leaves Alt+Arrow and Alt+W to text fields (word movement on macOS)', async () => {
    routes();
    app('/books/b1/chapters/c1');
    await screen.findByText('Text of c1.');
    for (const n of [1, 2]) await userEvent.dblClick(row(n));
    const before = here;
    const search = screen.getByRole('searchbox', { name: 'Search chapters' });
    await userEvent.click(search);
    await userEvent.keyboard('{Alt>}{ArrowLeft}{ArrowRight}w{/Alt}');
    expect(here).toBe(before);
    expect(tabs()).toHaveLength(2);
  });

  it('a double click on a Chapter\'s checkbox does not pin it', async () => {
    routes();
    app('/books/b1/chapters/c1');
    await screen.findByText('Text of c1.');
    await userEvent.dblClick(screen.getByRole('checkbox', { name: 'Select Chapter 2' }));
    expect(names()).toEqual(['Chapter 1']);
  });

  it('keeps focus in the strip after Delete or Alt+W closes the focused tab', async () => {
    routes();
    app('/books/b1/chapters/c1');
    await screen.findByText('Text of c1.');
    for (const n of [1, 2, 3]) await userEvent.dblClick(row(n));
    screen.getByRole('tab', { name: 'Chapter 3' }).focus();
    await userEvent.keyboard('{Alt>}w{/Alt}');
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('tab', { name: 'Chapter 2' })));
    await userEvent.keyboard('{Delete}');
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('tab', { name: 'Chapter 1' })));
  });

  it('goes to the neighbour when the active tab\'s Chapter disappears', async () => {
    localStorage.setItem(
      'audiobook.studio.layout.b1',
      JSON.stringify({ tabs: [{ kind: 'chapter', chapterId: 'c1', pinned: true }, { kind: 'chapter', chapterId: 'c3', pinned: true }], activeKey: 'chapter:c3' })
    );
    let fewer = false;
    routes({ 'PATCH /api/studio/books/b1/chapters': 204, '/api/studio/books/b1': () => (fewer ? { ...book, chapters: book.chapters.filter((c) => c.id !== 'c3') } : book) });
    app('/books/b1/chapters/c3');
    await screen.findByText('Text of c3.');
    expect(names()).toEqual(['Chapter 1', 'Chapter 3']);
    fewer = true;
    await choose('Chapter actions', 'Set to Leave out'); // reloads the Book
    await waitFor(() => expect(here).toBe('/books/b1/chapters/c1'));
    expect(names()).toEqual(['Chapter 1']);
  });

  it('opens a Chapter reached with Alt+Down as a tab, following the rows shown', async () => {
    routes();
    app('/books/b1/chapters/c1');
    await screen.findByText('Text of c1.');
    await userEvent.type(screen.getByRole('searchbox', { name: 'Search chapters' }), '1'); // 1, 10, 11, 12, 13, 14
    await userEvent.keyboard('{Alt>}{ArrowDown}{/Alt}');
    expect(here).toBe('/books/b1/chapters/c1'); // a text field keeps the keys
    screen.getByTestId('chapter-text').focus();
    await userEvent.keyboard('{Alt>}{ArrowDown}{/Alt}');
    await screen.findByText('Text of c10.');
    expect(names()).toEqual(['Chapter 10']);
  });

  it('keeps working when storage is unavailable', async () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('denied');
    });
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('denied');
    });
    routes();
    app('/books/b1/chapters/c1');
    await screen.findByText('Text of c1.');
    await waitFor(() => expect(names()).toEqual(['Chapter 1']));
    vi.restoreAllMocks();
  });

  it('refuses a Chapter reached by URL when all 12 tabs are pinned and stays on the active tab', async () => {
    localStorage.setItem(
      'audiobook.studio.layout.b1',
      JSON.stringify({ tabs: ids.slice(0, 12).map((chapterId) => ({ kind: 'chapter', chapterId, pinned: true })), activeKey: 'chapter:c2' })
    );
    routes();
    app('/books/b1/chapters/c13');
    await waitFor(() => expect(here).toBe('/books/b1/chapters/c2'));
    expect(screen.getByText(/Every open tab is pinned/)).toBeTruthy();
  });
});

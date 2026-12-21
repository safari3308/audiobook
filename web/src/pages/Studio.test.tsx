import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Route, Routes } from 'react-router-dom';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { BookPage } from './BookPage';
import { BooksPage } from './BooksPage';
import { ChapterPage } from './ChapterPage';

beforeEach(() => activateLocale('en'));
afterEach(() => vi.unstubAllGlobals());

const summary = {
  id: 'b1', title: 'Dế Mèn', author: 'Tô Hoài', language: 'vi', voice: '', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: true, chapterCount: 2, createdAt: '', updatedAt: '1',
};
const detail = {
  ...summary,
  chapters: [
    { id: 'c1', title: 'Chương 1', excluded: false, paragraphCount: 3, characterCount: 120 },
    { id: 'c2', title: 'Chương 2', excluded: true, paragraphCount: 1, characterCount: 40 },
  ],
};
const chapter = {
  id: 'c1', title: 'Chương 1', excluded: false,
  paragraphs: [
    { kind: 'heading', sentences: [{ id: 'h-0', text: 'Chương 1' }] },
    { kind: 'text', sentences: [{ id: 'a-1', text: 'Một.' }, { id: 'b-2', text: 'Hai.' }] },
  ],
};

const ttsOk = {
  reachable: true, ffmpeg: true,
  voices: [{ id: 'Hải Đăng', name: 'Hải Đăng', gender: 'male', description: 'Nam · Bắc', languages: ['vi'] }],
};
const idle = { job: null, chapters: [] };
const narrationRoutes = { '/api/studio/tts?lang=vi': ttsOk, '/api/studio/books/b1/narration': idle };

function booksApp(route = '/') {
  return renderWithProviders(
    <Routes>
      <Route index element={<BooksPage />} />
      <Route path="books/:id" element={<BookPage />} />
      <Route path="books/:id/chapters/:cid" element={<ChapterPage />} />
    </Routes>,
    route
  );
}

describe('BooksPage', () => {
  it('lists books and links to them', async () => {
    routeFetch({ '/api/studio/books': [summary] });
    booksApp();
    const link = await screen.findByRole('link', { name: 'Dế Mèn' });
    expect(link.getAttribute('href')).toBe('/books/b1');
    expect(screen.getByText(/VI · 2 chapters/)).toBeTruthy();
  });

  it('shows a list error', async () => {
    routeFetch({});
    booksApp();
    expect((await screen.findByRole('alert')).textContent).toContain('not found');
  });

  it('imports a file and opens the new book', async () => {
    const f = routeFetch({
      '/api/studio/books': [],
      'POST /api/studio/books': summary,
      '/api/studio/books/b1': detail,
    });
    booksApp();
    await screen.findByText('No books yet. Import one to get started.');
    await userEvent.upload(screen.getByTestId('import-input'), new File(['hello'], 'a.txt'));
    expect(await screen.findByRole('heading', { name: 'Dế Mèn' })).toBeTruthy();
    expect(f.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(true);
  });

  it('shows the server message when the import fails', async () => {
    routeFetch({
      '/api/studio/books': [],
      'POST /api/studio/books': () => new Response(JSON.stringify({ error: 'unsupported file type' }), { status: 400 }),
    });
    booksApp();
    await userEvent.upload(await screen.findByTestId('import-input'), new File(['x'], 'a.txt'));
    expect((await screen.findByRole('alert')).textContent).toBe('unsupported file type');
  });

  it('imports a dropped file', async () => {
    routeFetch({ ...narrationRoutes, '/api/studio/books': [], 'POST /api/studio/books': summary, '/api/studio/books/b1': detail });
    booksApp();
    await screen.findByText('No books yet. Import one to get started.');
    const zone = screen.getByText('Drop an EPUB, PDF, TXT or Markdown file here').parentElement as HTMLElement;
    const file = new File(['x'], 'a.txt');
    const dropEvent = (type: string) => {
      const ev = new Event(type, { bubbles: true, cancelable: true });
      Object.assign(ev, { dataTransfer: { files: [file] } });
      return ev;
    };
    zone.dispatchEvent(dropEvent('dragover'));
    zone.dispatchEvent(dropEvent('dragleave'));
    zone.dispatchEvent(dropEvent('drop'));
    expect(await screen.findByRole('heading', { name: 'Dế Mèn' })).toBeTruthy();
  });

  it('asks before deleting and reloads the list', async () => {
    let books = [summary];
    routeFetch({
      '/api/studio/books': () => books,
      'DELETE /api/studio/books/b1': () => {
        books = [];
        return 204;
      },
    });
    booksApp();
    await userEvent.click(await screen.findByRole('button', { name: 'Delete' }));
    const dialog = screen.getByRole('alertdialog');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('alertdialog')).toBeNull();

    await userEvent.click(screen.getByRole('button', { name: 'Delete' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Delete' }));
    expect(await screen.findByText('No books yet. Import one to get started.')).toBeTruthy();
  });

  it('shows an error when deleting fails', async () => {
    routeFetch({ '/api/studio/books': [{ ...summary, hasCover: false }], 'DELETE /api/studio/books/b1': () => new Response(JSON.stringify({ error: 'nope' }), { status: 500 }) });
    booksApp();
    await userEvent.click(await screen.findByRole('button', { name: 'Delete' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Delete' }));
    expect((await screen.findByRole('alert')).textContent).toBe('nope');
  });
});

describe('BookPage', () => {
  it('shows metadata and chapters, saves changes and toggles inclusion', async () => {
    const calls: string[] = [];
    routeFetch({
      ...narrationRoutes,
      '/api/studio/books/b1': detail,
      'PUT /api/studio/books/b1': (init?: RequestInit) => {
        calls.push(String(init?.body));
        return summary;
      },
      'PATCH /api/studio/books/b1/chapters/c1': (init?: RequestInit) => {
        calls.push(String(init?.body));
        return {};
      },
    });
    booksApp('/books/b1');
    expect(await screen.findByRole('heading', { name: 'Dế Mèn' })).toBeTruthy();
    expect(screen.getByText(/120 characters/)).toBeTruthy();

    const title = screen.getByRole('textbox', { name: 'Title' });
    await userEvent.clear(title);
    await userEvent.type(title, 'Mới');
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Language' }), 'en');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByText('Saved.')).toBeTruthy();
    expect(calls[0]).toBe('{"title":"Mới","author":"Tô Hoài","language":"en"}');

    await userEvent.click(screen.getByRole('checkbox', { name: 'Include Chương 1' }));
    await waitFor(() => expect(calls[1]).toBe('{"excluded":true}'));
  });

  it('shows the error when saving fails', async () => {
    routeFetch({
      ...narrationRoutes,
      '/api/studio/books/b1': detail,
      'PUT /api/studio/books/b1': () => new Response(JSON.stringify({ error: 'title is required' }), { status: 400 }),
    });
    booksApp('/books/b1');
    await userEvent.click(await screen.findByRole('button', { name: 'Save' }));
    expect((await screen.findByRole('alert')).textContent).toBe('title is required');
    expect(screen.queryByText('Saved.')).toBeNull();
  });

  it('shows a load error', async () => {
    routeFetch({});
    booksApp('/books/b1');
    expect((await screen.findByRole('alert')).textContent).toContain('not found');
  });
});

describe('ChapterPage', () => {
  const base = '/api/studio/books/b1/chapters/c1';

  it('edits, deletes and renames', async () => {
    const calls: string[] = [];
    const record = (label: string) => (init?: RequestInit) => {
      calls.push(`${label} ${init?.body ?? ''}`);
      return 204;
    };
    routeFetch({
      ...narrationRoutes,
      [base]: chapter,
      [`PUT ${base}/paragraphs/1`]: record('edit'),
      [`DELETE ${base}/paragraphs/1`]: record('delete'),
      [`PATCH ${base}`]: record('patch'),
      [`POST ${base}/merge-next`]: record('merge'),
    });
    booksApp('/books/b1/chapters/c1');
    expect(await screen.findByText('Một. Hai.')).toBeTruthy();

    await userEvent.click(screen.getAllByRole('button', { name: 'Edit' })[1]);
    const box = screen.getByRole('textbox', { name: 'Paragraph text' });
    await userEvent.clear(box);
    await userEvent.type(box, 'Mới.');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(calls).toContain('edit {"text":"Mới."}'));

    await userEvent.click(screen.getAllByRole('button', { name: 'Edit' })[0]);
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));

    await userEvent.click(screen.getAllByRole('button', { name: 'Delete' })[1]);
    await waitFor(() => expect(calls.some((c) => c.startsWith('delete'))).toBe(true));

    const title = screen.getByRole('textbox', { name: 'Chapter title' });
    await userEvent.type(title, ' mới');
    await userEvent.click(screen.getByRole('button', { name: 'Rename' }));
    await waitFor(() => expect(calls).toContain('patch {"title":"Chương 1 mới"}'));

    await userEvent.click(screen.getByRole('checkbox'));
    await waitFor(() => expect(calls).toContain('patch {"excluded":true}'));
    await userEvent.click(screen.getByRole('button', { name: 'Merge with next chapter' }));
    await waitFor(() => expect(calls.some((c) => c.startsWith('merge'))).toBe(true));
  });

  it('starts a new chapter and opens it', async () => {
    const withTail = {
      ...chapter,
      paragraphs: [...chapter.paragraphs, { kind: 'text', sentences: [{ id: 'c-3', text: 'Ba.' }] }],
    };
    routeFetch({
      ...narrationRoutes,
      [base]: withTail,
      [`POST ${base}/split`]: () => new Response(JSON.stringify({ id: 'c9' }), { status: 201 }),
      '/api/studio/books/b1/chapters/c9': { ...chapter, id: 'c9', title: 'Một. Hai.' },
    });
    window.scrollTo = vi.fn();
    booksApp('/books/b1/chapters/c1');
    const buttons = await screen.findAllByRole('button', { name: 'Start new chapter here' });
    expect(buttons).toHaveLength(1); // not on the first paragraph, nor on a last body paragraph
    await userEvent.click(buttons[0]);
    expect(await screen.findByDisplayValue('Một. Hai.')).toBeTruthy();
  });

  it('offers the split button on a last paragraph only when it is a heading', async () => {
    const endsWithHeading = {
      ...chapter,
      paragraphs: [...chapter.paragraphs, { kind: 'heading', sentences: [{ id: 'd-3', text: 'Chương 2' }] }],
    };
    routeFetch({ ...narrationRoutes, [base]: endsWithHeading });
    booksApp('/books/b1/chapters/c1');
    expect(await screen.findAllByRole('button', { name: 'Start new chapter here' })).toHaveLength(2);
  });

  it('shows action errors and load errors', async () => {
    routeFetch({
      ...narrationRoutes,
      [base]: chapter,
      [`POST ${base}/merge-next`]: () => new Response(JSON.stringify({ error: 'this is the last chapter' }), { status: 400 }),
    });
    booksApp('/books/b1/chapters/c1');
    await userEvent.click(await screen.findByRole('button', { name: 'Merge with next chapter' }));
    expect((await screen.findByRole('alert')).textContent).toBe('this is the last chapter');

    routeFetch({});
    booksApp('/books/b1/chapters/zz');
    expect((await screen.findAllByRole('alert')).length).toBeGreaterThan(0);
  });
});

describe('ChapterPage safety', () => {
  const base = '/api/studio/books/b1/chapters/c1';

  it('locks other actions while a paragraph is being edited', async () => {
    routeFetch({ ...narrationRoutes, [base]: chapter });
    booksApp('/books/b1/chapters/c1');
    await screen.findByText('Một. Hai.');
    await userEvent.click(screen.getAllByRole('button', { name: 'Edit' })[1]);
    const deletes = screen.getAllByRole('button', { name: 'Delete' }) as HTMLButtonElement[];
    expect(deletes.every((b) => b.disabled)).toBe(true);
  });

  it('ignores a second click while a request is running', async () => {
    let calls = 0;
    let release: () => void = () => {};
    const gate = new Promise<void>((r) => (release = r));
    routeFetch({
      ...narrationRoutes,
      [base]: chapter,
      [`DELETE ${base}/paragraphs/1`]: async () => {
        calls++;
        await gate;
        return 204;
      },
    });
    booksApp('/books/b1/chapters/c1');
    await screen.findByText('Một. Hai.');
    const del = screen.getAllByRole('button', { name: 'Delete' })[1];
    await userEvent.click(del);
    await userEvent.click(del);
    release();
    await waitFor(() => expect(calls).toBe(1));
  });
});

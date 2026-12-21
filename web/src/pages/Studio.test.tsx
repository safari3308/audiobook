import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Route, Routes } from 'react-router-dom';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { BookPage } from './BookPage';
import { BooksPage } from './BooksPage';
import { ChapterPage } from './ChapterPage';
import { rememberPattern } from '../lib/chapterSearch';

beforeEach(() => {
  activateLocale('en');
  rememberPattern('b1', '');
});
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
    expect(screen.getByText('VI')).toBeTruthy();
    expect(screen.getByText('2 chapters')).toBeTruthy();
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

  it('opens the file picker from the Import book button', async () => {
    routeFetch({ '/api/studio/books': [summary] });
    booksApp();
    await screen.findByRole('link', { name: 'Dế Mèn' });
    const click = vi.spyOn(screen.getByTestId('import-input') as HTMLInputElement, 'click');
    await userEvent.click(screen.getByRole('button', { name: 'Import book' }));
    expect(click).toHaveBeenCalled();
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

describe('BookPage workspace', () => {
  it('shows the three columns, searches Chapters by title and opens a Chapter in the centre', async () => {
    routeFetch({
      ...narrationRoutes,
      '/api/studio/books/b1': { ...detail, chapters: [{ ...detail.chapters[0], title: 'Đại Hoang' }, detail.chapters[1]] },
      '/api/studio/books/b1/chapters/c1': chapter,
    });
    renderWithProviders(
      <Routes>
        <Route path="books/:id" element={<BookPage />}>
          <Route path="chapters/:cid" element={<ChapterPage />} />
        </Route>
      </Routes>,
      '/books/b1',
    );
    expect(await screen.findByText('Select a chapter to read and edit it.')).toBeTruthy();
    expect(screen.getByRole('complementary', { name: 'Book settings' })).toBeTruthy();
    expect(screen.getAllByText('2 chapters')).toHaveLength(2); // header badge and rail count
    await userEvent.type(screen.getByRole('searchbox', { name: 'Search chapters' }), 'dai');
    expect(screen.getAllByRole('link').map((a) => a.textContent)).toContain('Đại Hoang');
    expect(screen.queryByRole('link', { name: 'Chương 2' })).toBeNull();
    expect(screen.getByText('1 of 2 chapters')).toBeTruthy();
    await userEvent.type(screen.getByRole('searchbox', { name: 'Search chapters' }), 'zzz');
    expect(screen.getByText('No chapters match.')).toBeTruthy();
  });

  it('keeps the Chapter list in step with the open Chapter', async () => {
    let title = 'Chương 1';
    routeFetch({
      ...narrationRoutes,
      '/api/studio/books/b1': () => ({ ...detail, chapters: [{ ...detail.chapters[0], title }, detail.chapters[1]] }),
      '/api/studio/books/b1/chapters/c1': () => ({ ...chapter, title }),
      'PATCH /api/studio/books/b1/chapters/c1': () => {
        title = 'Mở đầu';
        return {};
      },
    });
    renderWithProviders(
      <Routes>
        <Route path="books/:id" element={<BookPage />}>
          <Route path="chapters/:cid" element={<ChapterPage />} />
        </Route>
      </Routes>,
      '/books/b1/chapters/c1',
    );
    const input = await screen.findByRole('textbox', { name: 'Chapter title' });
    await userEvent.clear(input);
    await userEvent.type(input, 'Mở đầu');
    await userEvent.click(screen.getByRole('button', { name: 'Rename' }));
    expect(await screen.findByRole('link', { name: 'Mở đầu' })).toBeTruthy();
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
    expect(calls[0]).toBe('{"title":"Mới","author":"Tô Hoài","language":"en","contributors":[],"credits":""}');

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

  describe('search and navigation', () => {
    const many = {
      id: 'c1', title: 'Chương 1', excluded: false,
      paragraphs: [
        { kind: 'text', sentences: [{ id: 'a', text: 'Chương 9 mở đầu' }] },
        { kind: 'heading', sentences: [{ id: 'b', text: 'Chương 2: Toan Nghê' }] },
        { kind: 'text', sentences: [{ id: 'c', text: 'Nội dung.' }] },
        { kind: 'text', sentences: [{ id: 'd', text: 'chương 3 nữa' }] },
        { kind: 'text', sentences: [{ id: 'e', text: 'Hết.' }] },
      ],
    };

    it('links to the previous and next chapters, disabled at the ends', async () => {
      routeFetch({ ...narrationRoutes, [base]: chapter, '/api/studio/books/b1': detail });
      booksApp('/books/b1/chapters/c1');
      const next = await screen.findByRole('link', { name: 'Next chapter →' });
      expect(next.getAttribute('href')).toBe('/books/b1/chapters/c2');
      expect(next.getAttribute('title')).toBe('Chương 2');
      expect(screen.queryByRole('link', { name: '← Previous chapter' })).toBeNull();
    });

    it('highlights matches, steps through them and reports bad patterns', async () => {
      routeFetch({ ...narrationRoutes, [base]: many, '/api/studio/books/b1': detail });
      booksApp('/books/b1/chapters/c1');
      const box = await screen.findByLabelText('Search paragraphs (regular expression)');
      await userEvent.type(box, '^chương \\d');
      expect(await screen.findByText('1 of 3')).toBeTruthy();
      expect(document.querySelectorAll('mark')).toHaveLength(3);
      await userEvent.type(box, '{Enter}');
      expect(screen.getByText('2 of 3')).toBeTruthy();
      await userEvent.type(box, '{Shift>}{Enter}{/Shift}');
      expect(screen.getByText('1 of 3')).toBeTruthy();
      await userEvent.clear(box);
      await userEvent.type(box, '(');
      expect((await screen.findByRole('alert')).textContent).not.toBe('');
      await userEvent.clear(box);
      await userEvent.type(box, 'a*');
      expect((await screen.findByRole('alert')).textContent).toBe('Pattern matches empty text');
      await userEvent.clear(box);
      await userEvent.type(box, 'zzz');
      expect(await screen.findByText('No matches')).toBeTruthy();
    });

    it('splits at all matches after confirming and opens the first new chapter', async () => {
      window.scrollTo = vi.fn();
      const f = routeFetch({
        ...narrationRoutes,
        [base]: many,
        '/api/studio/books/b1': detail,
        [`POST ${base}/split-many`]: () =>
          new Response(JSON.stringify({ created: [{ id: 'n1', title: 'x' }, { id: 'n2', title: 'y' }], skipped: 1 }), { status: 201 }),
        '/api/studio/books/b1/chapters/n1': { ...many, id: 'n1', title: 'x' },
      });
      booksApp('/books/b1/chapters/c1');
      await userEvent.type(await screen.findByLabelText('Search paragraphs (regular expression)'), '^chương \\d');
      await userEvent.click(await screen.findByRole('button', { name: 'Split at all matches (2)' }));
      await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Split' }));
      expect(await screen.findByText('Created 2 chapters, skipped 1.')).toBeTruthy();
      const call = f.mock.calls.find(([u]) => String(u).endsWith('/split-many'));
      expect(JSON.parse(String(call?.[1]?.body))).toEqual({ paragraphs: [1, 3] });
    });

    it('keeps the pattern when moving to another chapter of the same book', async () => {
      routeFetch({
        ...narrationRoutes,
        [base]: many,
        '/api/studio/books/b1': detail,
        '/api/studio/books/b1/chapters/c2': { ...many, id: 'c2', title: 'Chương 2' },
      });
      booksApp('/books/b1/chapters/c1');
      await userEvent.type(await screen.findByLabelText('Search paragraphs (regular expression)'), 'Hết');
      await userEvent.click(await screen.findByRole('link', { name: 'Next chapter →' }));
      await waitFor(() =>
        expect((screen.getByLabelText('Search paragraphs (regular expression)') as HTMLInputElement).value).toBe('Hết'),
      );
    });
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

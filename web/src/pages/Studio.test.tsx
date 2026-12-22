import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { routeFetch } from '../test/helpers';
import { choose, openMenu, renderStudio } from '../test/studio';
import { rememberFind } from '../lib/chapterSearch';

beforeEach(() => {
  activateLocale('en');
  rememberFind('b1', { pattern: '', open: false });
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
const narrationRoutes = { '/api/studio/tts?lang=vi': ttsOk, '/api/studio/books/b1/narration': idle, '/api/studio/books/b1': detail };

const booksApp = (route = '/') => renderStudio(route);
const openFind = async () => {
  await userEvent.click(await screen.findByRole('button', { name: 'Find in chapter' }));
  return screen.getByLabelText('Search paragraphs (regular expression)');
};

describe('BooksPage', () => {
  it('lists books and links to them', async () => {
    routeFetch({ '/api/studio/books': [summary] });
    booksApp();
    const link = await screen.findByRole('link', { name: 'Dế Mèn' });
    expect(link.getAttribute('href')).toBe('/books/b1');
    expect(screen.getByText('VI')).toBeTruthy();
    expect(within(screen.getAllByRole('row')[1]).getAllByRole('cell').map((c) => c.textContent)).toContain('2'); // Chapters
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
    await screen.findByText('No books yet');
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
    await screen.findByText('No books yet');
    const page = screen.getByTestId('books-page');
    const file = new File(['x'], 'a.txt');
    const files = { dataTransfer: { types: ['Files'], files: [file] } };
    fireEvent.dragOver(page, { dataTransfer: { types: ['text/plain'], files: [] } }); // dragged text is not a file
    expect(screen.queryByText('Drop the file to import it')).toBeNull();
    fireEvent.dragOver(page, files);
    expect(screen.getByText('Drop the file to import it')).toBeTruthy();
    fireEvent.dragLeave(page, files);
    expect(screen.queryByText('Drop the file to import it')).toBeNull();
    fireEvent.drop(page, files);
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
    await choose('Actions for Dế Mèn', 'Delete');
    const dialog = screen.getByRole('alertdialog');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('alertdialog')).toBeNull();

    await choose('Actions for Dế Mèn', 'Delete');
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Delete' }));
    expect(await screen.findByText('No books yet')).toBeTruthy();
  });

  it('shows an error when deleting fails', async () => {
    routeFetch({ '/api/studio/books': [{ ...summary, hasCover: false }], 'DELETE /api/studio/books/b1': () => new Response(JSON.stringify({ error: 'nope' }), { status: 500 }) });
    booksApp();
    await choose('Actions for Dế Mèn', 'Delete');
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Delete' }));
    expect((await screen.findByRole('alert')).textContent).toBe('nope');
  });
});

describe('BookPage workspace', () => {
  it('shows the Chapters next to the text with everything else closed, searches Chapters by title and opens a Chapter in the centre', async () => {
    routeFetch({
      ...narrationRoutes,
      '/api/studio/books/b1': { ...detail, chapters: [{ ...detail.chapters[0], title: 'Đại Hoang' }, detail.chapters[1]] },
      '/api/studio/books/b1/chapters/c1': chapter,
    });
    booksApp('/books/b1');
    expect(await screen.findByText('Select a chapter to read and edit it.')).toBeTruthy();
    expect(screen.queryByRole('dialog')).toBeNull(); // the drawer
    expect(screen.queryByRole('region', { name: 'Panel' })).toBeNull(); // the bottom panel
    expect(screen.getByText('2 chapters')).toBeTruthy();
    expect(screen.getAllByRole('checkbox').map((c) => c.getAttribute('aria-label'))).toEqual(['Select Đại Hoang', 'Select Chương 2']); // one per row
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
    booksApp('/books/b1/chapters/c1');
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
    let book = detail;
    routeFetch({
      ...narrationRoutes,
      '/api/studio/books/b1': () => book,
      'PUT /api/studio/books/b1': (init?: RequestInit) => {
        calls.push(String(init?.body));
        book = { ...detail, title: 'Mới', language: 'en', updatedAt: '2' };
        return summary;
      },
      'PATCH /api/studio/books/b1/chapters': (init?: RequestInit) => {
        calls.push(String(init?.body));
        return 204;
      },
    });
    booksApp('/books/b1');
    expect(await screen.findByRole('heading', { name: 'Dế Mèn' })).toBeTruthy();
    await choose('Book actions', 'Book details');

    const title = screen.getByRole('textbox', { name: 'Title' });
    await userEvent.clear(title);
    await userEvent.type(title, 'Mới');
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Language' }), 'en');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByText('Saved.')).toBeTruthy();
    expect(calls[0]).toBe('{"title":"Mới","author":"Tô Hoài","language":"en","contributors":[],"credits":""}');

    await choose('Actions for Chương 1', 'Exclude');
    await waitFor(() => expect(calls[1]).toBe('{"ids":["c1"],"excluded":true}'));
  });

  it('shows the error when saving fails', async () => {
    routeFetch({
      ...narrationRoutes,
      '/api/studio/books/b1': detail,
      'PUT /api/studio/books/b1': () => new Response(JSON.stringify({ error: 'title is required' }), { status: 400 }),
    });
    booksApp('/books/b1');
    await choose('Book actions', 'Book details');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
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
      'PATCH /api/studio/books/b1/chapters': record('exclude'),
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

    await choose('Chapter actions', 'Exclude');
    await waitFor(() => expect(calls).toContain('exclude {"ids":["c1"],"excluded":true}'));
    await choose('Chapter actions', 'Merge with next chapter');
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
    expect(buttons).toHaveLength(2); // on every paragraph but the first
    await userEvent.click(buttons[0]);
    expect(await screen.findByDisplayValue('Một. Hai.')).toBeTruthy();
  });

  it('offers the split button on a last heading', async () => {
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

    it('goes to the next and previous chapter with Alt+Down and Alt+Up, and stops at the ends', async () => {
      const c2 = { ...chapter, id: 'c2', title: 'Chương 2', paragraphs: [{ kind: 'text', sentences: [{ id: 'z', text: 'Của hai.' }] }] };
      routeFetch({ ...narrationRoutes, [base]: chapter, '/api/studio/books/b1/chapters/c2': c2 });
      booksApp('/books/b1/chapters/c1');
      await screen.findByText('Một. Hai.');
      await userEvent.keyboard('{Alt>}{ArrowUp}{/Alt}');
      expect(screen.getByText('Một. Hai.')).toBeTruthy();
      await userEvent.keyboard('{Alt>}{ArrowDown}{/Alt}');
      expect(await screen.findByText('Của hai.')).toBeTruthy();
      await userEvent.keyboard('{Alt>}{ArrowDown}{/Alt}');
      expect(screen.getByText('Của hai.')).toBeTruthy();
      await userEvent.keyboard('{Alt>}{ArrowUp}{/Alt}');
      expect(await screen.findByText('Một. Hai.')).toBeTruthy();
    });

    it('keeps the typed text of an open paragraph when the chapter is renamed or Alt+Down is pressed on Save', async () => {
      let title = 'Chương 1';
      const c2 = { ...chapter, id: 'c2', title: 'Chương 2', paragraphs: [{ kind: 'text', sentences: [{ id: 'z', text: 'Của hai.' }] }] };
      routeFetch({
        ...narrationRoutes,
        [base]: () => ({ ...chapter, title }),
        '/api/studio/books/b1/chapters/c2': c2,
        [`PATCH ${base}`]: () => {
          title = 'Mở đầu';
          return {};
        },
      });
      booksApp('/books/b1/chapters/c1');
      await screen.findByText('Một. Hai.');
      await userEvent.click(screen.getAllByRole('button', { name: 'Edit' })[0]);
      const box = () => screen.getByRole('textbox', { name: 'Paragraph text' }) as HTMLTextAreaElement;
      await userEvent.type(box(), ' Thêm.');
      const typed = box().value;
      const input = screen.getByRole('textbox', { name: 'Chapter title' });
      await userEvent.clear(input);
      await userEvent.type(input, 'Mở đầu{Enter}');
      await waitFor(() => expect(screen.queryByRole('button', { name: 'Rename' })).toBeNull());
      expect(box().value).toBe(typed);
      screen.getByRole('button', { name: 'Save' }).focus();
      await userEvent.keyboard('{Alt>}{ArrowDown}{/Alt}');
      expect(box().value).toBe(typed);
      expect(screen.queryByText('Của hai.')).toBeNull();
      await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
      await userEvent.keyboard('{Alt>}{ArrowDown}{/Alt}');
      expect(await screen.findByText('Của hai.')).toBeTruthy();
    });

    it('highlights matches, steps through them and reports bad patterns', async () => {
      routeFetch({ ...narrationRoutes, [base]: many, '/api/studio/books/b1': detail });
      booksApp('/books/b1/chapters/c1');
      const box = await openFind();
      await userEvent.type(box, '^chương \\d');
      expect(await screen.findByText('1 of 3')).toBeTruthy();
      expect(document.querySelectorAll('mark')).toHaveLength(3);
      await userEvent.type(box, '{Enter}');
      expect(screen.getByText('2 of 3')).toBeTruthy();
      await userEvent.type(box, '{Shift>}{Enter}{/Shift}');
      expect(screen.getByText('1 of 3')).toBeTruthy();
      await userEvent.click(screen.getByRole('button', { name: 'Previous match' }));
      expect(screen.getByText('3 of 3')).toBeTruthy(); // wraps around
      await userEvent.click(screen.getByRole('button', { name: 'Next match' }));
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
      await userEvent.type(await openFind(), '^chương \\d');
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
      await userEvent.type(await openFind(), 'Hết');
      await userEvent.click(screen.getByRole('link', { name: 'Chương 2' }));
      await waitFor(() => expect((screen.getByRole('textbox', { name: 'Chapter title' }) as HTMLInputElement).value).toBe('Chương 2'));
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
    await choose('Chapter actions', 'Merge with next chapter');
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

describe('finding in a chapter', () => {
  const base = '/api/studio/books/b1/chapters/c1';

  it('opens with Ctrl+F from the Chapter only, closes with Escape and stops highlighting', async () => {
    routeFetch({ ...narrationRoutes, [base]: chapter });
    booksApp('/books/b1/chapters/c1');
    await screen.findByText('Một. Hai.');
    screen.getByRole('searchbox', { name: 'Search chapters' }).focus();
    await userEvent.keyboard('{Control>}f{/Control}');
    expect(screen.queryByRole('search')).toBeNull(); // the browser's own find keeps the key

    await userEvent.click(screen.getByText('Một. Hai.'));
    await userEvent.keyboard('{Control>}f{/Control}');
    const box = screen.getByLabelText('Search paragraphs (regular expression)');
    expect(document.activeElement).toBe(box);
    await userEvent.keyboard('Hai');
    expect(document.querySelectorAll('mark')).toHaveLength(1);
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('search')).toBeNull();
    expect(document.querySelectorAll('mark')).toHaveLength(0);
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Find in chapter' }));

    await userEvent.click(screen.getByRole('button', { name: 'Find in chapter' }));
    expect((screen.getByLabelText('Search paragraphs (regular expression)') as HTMLInputElement).value).toBe('Hai');
    await userEvent.click(screen.getByRole('button', { name: 'Close find' }));
    expect(screen.queryByRole('search')).toBeNull();
  });
});

describe('selecting chapters', () => {
  const three = { ...detail, voice: 'Hải Đăng', chapters: ['c1', 'c2', 'c3', 'c4'].map((id, i) => ({ id, title: `Chương ${i + 1}`, excluded: id === 'c4', paragraphCount: 1, characterCount: 10 })) };
  const box = (n: number) => screen.getByRole('checkbox', { name: `Select Chương ${n}` }) as HTMLInputElement;

  it('excludes a range in one request and then selects nothing', async () => {
    const calls: string[] = [];
    routeFetch({
      ...narrationRoutes,
      '/api/studio/books/b1': three,
      'PATCH /api/studio/books/b1/chapters': (init?: RequestInit) => {
        calls.push(String(init?.body));
        return 204;
      },
    });
    booksApp('/books/b1');
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select Chương 1' }));
    fireEvent.click(box(3), { shiftKey: true });
    const bar = within(screen.getByRole('group', { name: 'Selected chapters' }));
    expect(bar.getByText('3 selected')).toBeTruthy();
    expect(screen.queryByRole('searchbox', { name: 'Search chapters' })).toBeNull(); // the bar takes its place
    const menu = await openMenu('More actions for the selected chapters');
    expect(menu.getByRole('menuitem', { name: /^Include/ }).textContent).toContain('All selected chapters are included');
    await userEvent.click(menu.getByRole('menuitem', { name: 'Exclude' }));
    await waitFor(() => expect(calls).toEqual(['{"ids":["c1","c2","c3"],"excluded":true}']));
    await waitFor(() => expect(box(2).checked).toBe(false));
    expect(screen.queryByRole('group', { name: 'Selected chapters' })).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('searchbox', { name: 'Search chapters' })); // the bar took its button with it
  });

  it('never acts on a selected chapter that a filter hides', async () => {
    const starts: string[] = [];
    routeFetch({
      ...narrationRoutes,
      '/api/studio/books/b1': three,
      '/api/studio/books/b1/narration': {
        job: null,
        chapters: [
          { id: 'c1', state: 'ready', parts: 1, durationSeconds: 5 },
          { id: 'c2', state: 'stale', parts: 1, durationSeconds: 5 },
        ],
      },
      'POST /api/studio/books/b1/narration': (init?: RequestInit) => {
        starts.push(String(init?.body));
        return { started: true };
      },
    });
    booksApp('/books/b1');
    const outdated = await screen.findByRole('button', { name: '1 outdated' });
    await userEvent.click(box(1));
    await userEvent.click(outdated);
    expect(screen.queryByRole('group', { name: 'Selected chapters' })).toBeNull();
    await userEvent.click(box(2));
    const bar = within(screen.getByRole('group', { name: 'Selected chapters' }));
    expect(bar.getByText('1 selected')).toBeTruthy();
    await userEvent.click(bar.getByRole('button', { name: 'Narrate again' }));
    await waitFor(() => expect(starts).toEqual(['{"chapters":["c2"]}']));
  });

  it('drops a chapter from the selection when its new state takes it out of the filter', async () => {
    let excluded = false;
    routeFetch({
      ...narrationRoutes,
      '/api/studio/books/b1': () => ({ ...three, chapters: three.chapters.map((c) => (c.id === 'c1' ? { ...c, excluded } : c)) }),
      'PATCH /api/studio/books/b1/chapters': () => {
        excluded = true;
        return 204;
      },
    });
    booksApp('/books/b1');
    await screen.findByRole('checkbox', { name: 'Select Chương 1' });
    await choose('Filter chapters', 'Not narrated');
    await userEvent.click(box(1));
    await userEvent.click(box(2));
    await choose('Actions for Chương 1', 'Exclude'); // from the row, so the selection is not cleared
    expect(await screen.findByText('1 selected')).toBeTruthy();
    expect(screen.queryByRole('checkbox', { name: 'Select Chương 1' })).toBeNull();
  });

  it('says which selected chapters narration skips, and clears the selection with Escape', async () => {
    const starts: string[] = [];
    routeFetch({
      ...narrationRoutes,
      '/api/studio/books/b1': three,
      'POST /api/studio/books/b1/narration': (init?: RequestInit) => {
        starts.push(String(init?.body));
        return { started: true };
      },
    });
    booksApp('/books/b1');
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select Chương 4' }));
    expect(screen.getByText('Excluded chapters are not narrated.')).toBeTruthy();
    const bar = () => within(screen.getByRole('group', { name: 'Selected chapters' }));
    expect(bar().getByRole('button', { name: 'Narrate' }).getAttribute('aria-disabled')).toBe('true');
    await userEvent.click(bar().getByRole('button', { name: 'Narrate' }));
    expect(starts).toEqual([]);
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('group', { name: 'Selected chapters' })).toBeNull();

    await userEvent.click(box(4));
    await userEvent.click(box(2));
    expect(screen.getByText('Excluded chapters are skipped when narrating: 1')).toBeTruthy();
    await userEvent.click(bar().getByRole('button', { name: 'Narrate' }));
    await waitFor(() => expect(starts).toEqual(['{"chapters":["c2"]}']));
    await waitFor(() => expect(screen.queryByRole('group', { name: 'Selected chapters' })).toBeNull());
  });
});

describe('filtering chapters', () => {
  it('filters by state, says so in the footer and keeps the open chapter that stops matching', async () => {
    let excluded = false;
    routeFetch({
      ...narrationRoutes,
      '/api/studio/books/b1': () => ({ ...detail, chapters: [{ ...detail.chapters[0], excluded }, detail.chapters[1], { ...detail.chapters[0], id: 'c3', title: 'Chương 3' }] }),
      '/api/studio/books/b1/chapters/c1': chapter,
      'PATCH /api/studio/books/b1/chapters': () => {
        excluded = true;
        return 204;
      },
    });
    booksApp('/books/b1/chapters/c1');
    await screen.findByText('Một. Hai.');
    const titles = () => within(screen.getByRole('list', { name: 'Chapters' })).getAllByRole('link').map((a) => a.textContent);
    await choose('Filter chapters', 'Not narrated');
    expect(titles()).toEqual(['Chương 1', 'Chương 3']);
    expect(screen.getByText(/2 of 3 chapters/).textContent).toContain('Not narrated');
    expect(screen.getByRole('button', { name: 'Filter chapters: Not narrated' })).toBeTruthy();
    await choose('Chapter actions', 'Exclude');
    expect(await screen.findByText('Excluded')).toBeTruthy();
    expect(titles()).toEqual(['Chương 1', 'Chương 3']); // still open, so it stays
    await userEvent.click(screen.getByRole('button', { name: 'Clear filter' }));
    expect(titles()).toHaveLength(3);
    expect(document.activeElement).toBe(screen.getByRole('searchbox', { name: 'Search chapters' }));
  });
});

describe('book drawer', () => {
  it('asks before unsaved details are dropped, keeps them across tabs and gives focus back', async () => {
    routeFetch(narrationRoutes);
    booksApp('/books/b1');
    await choose('Book actions', 'Book details');
    expect(document.activeElement).toBe(screen.getByRole('tab', { name: 'Book details' }));
    await userEvent.type(screen.getByRole('textbox', { name: 'Title' }), ' II');
    await userEvent.click(screen.getByRole('tab', { name: 'Export' }));
    await userEvent.click(screen.getByRole('tab', { name: 'Book details' }));
    expect((screen.getByRole('textbox', { name: 'Title' }) as HTMLInputElement).value).toBe('Dế Mèn II');
    await userEvent.keyboard('{Escape}');
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Cancel' }));
    expect(screen.getByRole('dialog', { name: 'Book details' })).toBeTruthy();
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Close panel' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Discard' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Book actions' }));
  });

  it('asks before unsaved details are lost by leaving for the Books page or closing the tab', async () => {
    routeFetch({ ...narrationRoutes, '/api/studio/books': [summary] });
    booksApp('/books/b1');
    const closing = () => !window.dispatchEvent(new Event('beforeunload', { cancelable: true }));
    await choose('Book actions', 'Book details');
    expect(closing()).toBe(false);
    await userEvent.type(screen.getByRole('textbox', { name: 'Title' }), ' II');
    expect(closing()).toBe(true);
    await userEvent.click(screen.getByRole('link', { name: 'All books' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Cancel' }));
    expect((screen.getByRole('textbox', { name: 'Title' }) as HTMLInputElement).value).toBe('Dế Mèn II');
    // Cancel forgets where the author was going: closing the drawer afterwards stays on the Book.
    await userEvent.click(screen.getByRole('button', { name: 'Close panel' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Discard' }));
    expect(screen.getByRole('button', { name: 'Book actions' })).toBeTruthy();

    await choose('Book actions', 'Book details');
    await userEvent.type(screen.getByRole('textbox', { name: 'Title' }), ' III');
    await userEvent.click(screen.getByRole('link', { name: 'All books' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Discard' }));
    expect(await screen.findByRole('heading', { name: 'Books' })).toBeTruthy();
    expect(closing()).toBe(false);
  });
});

describe('BooksPage status columns and settings', () => {
  it('fills in narrated and published after the list, and leaves a dash when that fails', async () => {
    routeFetch({
      '/api/studio/books': [summary, { ...summary, id: 'b2', title: 'Khác' }],
      '/api/studio/books/b1': detail,
      '/api/studio/books/b1/narration': { job: null, chapters: [{ id: 'c1', state: 'ready', parts: 1, durationSeconds: 5 }] },
      '/api/studio/publish': { configured: true, target: 'x' },
      '/api/studio/books/b1/publish': { state: 'changed', target: 'x', job: null },
    });
    booksApp();
    expect(await screen.findByText('1 of 1')).toBeTruthy();
    expect(screen.getByText('Changed since')).toBeTruthy();
    const other = within(screen.getByRole('link', { name: 'Khác' }).closest('tr') as HTMLElement);
    await waitFor(() => expect(other.getAllByText('—')).toHaveLength(2));
  });

  it('has the language and the TTS state in Settings', async () => {
    routeFetch({ '/api/studio/books': [], '/api/studio/tts?lang=en': ttsOk });
    booksApp();
    await userEvent.click(await screen.findByRole('button', { name: 'Settings' }));
    const settings = within(screen.getByRole('dialog', { name: 'Settings' }));
    expect(settings.getByRole('button', { name: 'Tiếng Việt' })).toBeTruthy();
    expect(await settings.findByText('TTS reachable')).toBeTruthy();
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Settings' }));
  });
});

describe('narrating from the chapter page', () => {
  it('narrates the open chapter, and an excluded one says why it cannot', async () => {
    const starts: string[] = [];
    routeFetch({
      ...narrationRoutes,
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      '/api/studio/books/b1/chapters/c1': chapter,
      '/api/studio/books/b1/chapters/c2': { ...chapter, id: 'c2', title: 'Chương 2', excluded: true },
      'POST /api/studio/books/b1/narration': (init?: RequestInit) => {
        starts.push(String(init?.body));
        return { started: true };
      },
    });
    booksApp('/books/b1/chapters/c1');
    const button = async () => within(await screen.findByRole('toolbar', { name: 'Chapter' })).getByRole('button', { name: 'Narrate' });
    await waitFor(async () => expect((await button()).getAttribute('aria-disabled')).toBe('false'));
    await userEvent.click(await button());
    await waitFor(() => expect(starts).toEqual(['{"chapters":["c1"]}']));
    await userEvent.click(screen.getByRole('link', { name: 'Chương 2' }));
    await screen.findByDisplayValue('Chương 2');
    expect(screen.getByText('Excluded from narration.')).toBeTruthy();
    await userEvent.click(await button());
    expect(starts).toHaveLength(1);
  });

  it('keeps the place of the keyboard after a paragraph is edited, deleted or split off', async () => {
    let paragraphs = chapter.paragraphs;
    const base = '/api/studio/books/b1/chapters/c1';
    routeFetch({
      ...narrationRoutes,
      [base]: () => ({ ...chapter, paragraphs }),
      '/api/studio/books/b1/chapters/c2': { ...chapter, id: 'c2', title: 'Chương 2' },
      [`PATCH ${base}/paragraphs/1`]: 204,
      [`PUT ${base}/paragraphs/1`]: 204,
      [`DELETE ${base}/paragraphs/1`]: () => {
        paragraphs = paragraphs.slice(0, 1);
        return 204;
      },
      [`POST ${base}/split`]: { id: 'c2' },
    });
    booksApp('/books/b1/chapters/c1');
    await screen.findByText('Một. Hai.');
    const place = () => (document.activeElement as HTMLElement).dataset.paragraph;
    await userEvent.click(screen.getAllByRole('button', { name: 'Edit' })[1]);
    expect(document.activeElement).toBe(screen.getByRole('textbox', { name: 'Paragraph text' }));
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(place()).toBe('1');
    await userEvent.click(screen.getAllByRole('button', { name: 'Edit' })[1]);
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(place()).toBe('1'));
    await userEvent.click(screen.getByRole('button', { name: 'Start new chapter here' }));
    await screen.findByDisplayValue('Chương 2');
    await waitFor(() => expect(document.activeElement).toBe(screen.getByTestId('chapter-text')));
    await userEvent.click(screen.getByRole('link', { name: 'Chương 1' }));
    await screen.findByDisplayValue('Chương 1');
    await userEvent.click(screen.getAllByRole('button', { name: 'Delete' })[1]);
    await waitFor(() => expect(place()).toBe('0')); // the last one is gone
  });

  it('shows why an edit was refused and keeps the text', async () => {
    routeFetch({
      ...narrationRoutes,
      '/api/studio/books/b1/chapters/c1': chapter,
      'DELETE /api/studio/books/b1/chapters/c1/paragraphs/1': () => new Response(JSON.stringify({ error: 'a chapter needs text' }), { status: 400 }),
    });
    booksApp('/books/b1/chapters/c1');
    await screen.findByText('Một. Hai.');
    await userEvent.click(screen.getAllByRole('button', { name: 'Delete' })[1]);
    expect((await screen.findByRole('alert')).textContent).toBe('a chapter needs text');
    expect(screen.getByText('Một. Hai.')).toBeTruthy();
  });
});

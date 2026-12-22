import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { routeFetch } from '../test/helpers';
import { choose, historyGo, openMenu, renderStudio } from '../test/studio';

beforeEach(() => {
  activateLocale('en');
  localStorage.clear();
  sessionStorage.clear();
});
afterEach(() => vi.unstubAllGlobals());

const chapter = (id: string, title: string) => ({ id, title, excluded: false, paragraphCount: 9, characterCount: 1000 });
const detail = (extra = {}) => ({
  id: 'b1', title: 'Dế Mèn', author: '', language: 'vi', voice: 'v', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: false, chapterCount: 3, createdAt: '', updatedAt: '1', undoSplit: false,
  chapters: [chapter('c1', 'Dế Mèn'), chapter('c2', 'Chương 3: Ba'), chapter('c3', 'Chương 5: Năm')],
  ...extra,
});
const match = (number: number, extra = {}) => ({
  paragraph: number, offset: 0, headingEnd: 13, number, text: `Chương ${number}`, title: `Chương ${number}: Tên`, before: 'trước', after: 'sau', ticked: true, hash: `h${number}`, ...extra,
});
const scanBody = {
  chapters: [
    { id: 'c1', matches: [match(1), match(2)] },
    { id: 'c2', matches: [match(4, { offset: 4, headingEnd: 27, title: 'Chương 4: Tên và chữ', ticked: false, reason: 'inside' })] },
  ],
  first: { id: 'c1', heading: '' },
};
const paragraphs = (...texts: string[]) => texts.map((text) => ({ kind: 'text', sentences: [{ id: text, text }] }));
const texts: Record<string, unknown> = {
  '/api/studio/books/b1/chapters/c1': { id: 'c1', title: 'Dế Mèn', excluded: false, paragraphs: paragraphs('Bìa', 'Chương 1: Tên', 'Chương 2: Tên') },
  '/api/studio/books/b1/chapters/c2': { id: 'c2', title: 'Chương 3: Ba', excluded: false, paragraphs: paragraphs('a', 'b', 'c', 'd', 'Rồi Chương 4: Tên và chữ sau') },
};
const tts = { reachable: true, ffmpeg: true, voices: [{ id: 'v', name: 'v', gender: 'male', description: '', languages: ['vi'] }] };
const idle = { job: null, chapters: [] };
const refuse = (status: number, error: string) => () => new Response(JSON.stringify({ error }), { status });

function page(routes: Record<string, unknown> = {}, path = '/books/b1') {
  const f = routeFetch({ '/api/studio/tts?lang=vi': tts, '/api/studio/books/b1/narration': idle, '/api/studio/books/b1': detail(), 'POST /api/studio/books/b1/scan': scanBody, ...texts, ...routes });
  renderStudio(path);
  return f;
}
async function review(routes: Record<string, unknown> = {}) {
  const f = page(routes);
  await choose('Book actions', 'Chapter numbers');
  return f;
}
const bodyOf = (f: ReturnType<typeof routeFetch>, end: string) => JSON.parse(String(f.mock.calls.find(([u]) => String(u).endsWith(end))?.[1]?.body));
const scans = (f: ReturnType<typeof routeFetch>) => f.mock.calls.filter(([u]) => String(u).endsWith('/scan')).length;
const region = () => screen.queryByRole('region', { name: 'Chapter numbers' });
const splitButton = () => within(region()!).getByRole('button', { name: /^Split/ });
const box = (name: string) => screen.getByRole('checkbox', { name }) as HTMLInputElement;
const confirm = async (label: string) => userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: label }));

describe('the notice', () => {
  it('offers the review after the Book opened, and Back returns to it', async () => {
    page();
    expect(await screen.findByText('2 chapters may be joined to others.')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Review' }));
    expect(document.activeElement).toBe(region());
    expect(screen.getByText('Found 3, 2 selected')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Back' }));
    expect(region()).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Review' }));
  });

  it('is dismissed for this Book, also after a reload', async () => {
    const f = page();
    await userEvent.click(await screen.findByRole('button', { name: 'Dismiss' }));
    expect(screen.queryByText(/may be joined/)).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('searchbox', { name: 'Search chapters' }));
    expect(localStorage.getItem('audiobook.chapterCheck.b1')).toBe('done');
    expect(scans(f)).toBe(1);
  });

  it('stays quiet when nothing is ticked, when the search fails and when the Book was answered', async () => {
    const f = page({ 'POST /api/studio/books/b1/scan': refuse(500, 'broken') });
    await waitFor(() => expect(scans(f)).toBe(1), { timeout: 2000 });
    expect(screen.queryByText(/may be joined/)).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
    // Opening the review tries again, and then it speaks up.
    await choose('Book actions', 'Chapter numbers');
    expect((await screen.findByRole('alert')).textContent).toBe('broken');
    expect(scans(f)).toBe(2);
  });

  it('does not search again in an answered Book', async () => {
    localStorage.setItem('audiobook.chapterCheck.b1', 'done');
    const f = page();
    await screen.findByRole('link', { name: 'Dế Mèn' });
    await new Promise((r) => setTimeout(r, 600));
    expect(scans(f)).toBe(0);
  });
});

describe('the review', () => {
  it('opens without a Gap and with nothing found', async () => {
    await review({ 'POST /api/studio/books/b1/scan': { chapters: [], first: { id: 'c1', heading: '' } } });
    expect(await screen.findByText('No headings found inside the chapters.')).toBeTruthy();
    expect(screen.getByText('Tick at least one heading to split.')).toBeTruthy();
    expect(splitButton().getAttribute('aria-disabled')).toBe('true');
    expect(localStorage.getItem('audiobook.numberPattern.b1')).toBeNull(); // only a pattern the author searched with is kept
  });

  it('shows the reasons and the result, which follows every tick', async () => {
    await review();
    expect(await screen.findByText('Inside a sentence')).toBeTruthy();
    const result = within(screen.getByRole('group', { name: 'Chapters before and after' }));
    expect(result.getByText('Phần mở đầu')).toBeTruthy();
    expect(result.getByText('Missing 4')).toBeTruthy();
    await userEvent.click(box('Split at Chương 4: Tên và chữ'));
    expect(result.queryByText('Missing 4')).toBeNull();
    expect(screen.getByText('No missing or repeated chapter numbers.')).toBeTruthy();
    expect(screen.getByText('Creates 3 new chapters')).toBeTruthy();
    const all = box('All headings in Dế Mèn');
    expect(all.checked).toBe(true);
    await userEvent.click(box('Split at Chương 1: Tên'));
    expect(all.indeterminate).toBe(true);
    await userEvent.click(all);
    expect(box('Split at Chương 1: Tên').checked).toBe(true);
    await userEvent.click(all);
    expect(screen.getByText('Creates 1 new chapter')).toBeTruthy();
  });

  it('says when new Chapters stay out of the narration', async () => {
    const book = (extra: object) => detail({ chapters: [{ ...chapter('c1', 'Dế Mèn'), excluded: true, ...extra }, ...detail().chapters.slice(1)] });
    await review({ '/api/studio/books/b1': book({}) });
    expect(await screen.findByText('2 new chapters will not be narrated, because the chapters they come from are excluded.')).toBeTruthy();
    cleanup();
    await review({ '/api/studio/books/b1': book({ openingPages: true }) });
    await screen.findByText('Found 3, 2 selected');
    expect(screen.queryByText(/will not be narrated/)).toBeNull();
  });

  it('names every reason', async () => {
    const reasons = ['exists', 'contents', 'order', 'text'].map((reason, i) => match(i + 6, { ticked: false, reason }));
    await review({ 'POST /api/studio/books/b1/scan': { ...scanBody, chapters: [{ id: 'c1', matches: reasons }] } });
    for (const text of ['Chapter 6 already exists', 'Looks like a table of contents', 'Number out of order', 'Looks like running text']) expect(await screen.findByText(text)).toBeTruthy();
  });

  it('ends a heading at another word, and splits after confirming', async () => {
    let split = false;
    const f = await review({
      '/api/studio/books/b1': () => (split ? detail({ undoSplit: true, chapters: [...detail().chapters, chapter('n1', 'Chương 6')] }) : detail()),
      'POST /api/studio/books/b1/split-bulk': () => {
        split = true;
        return { created: 3, skipped: 0 };
      },
    });
    await screen.findByText('Found 3, 2 selected');
    await userEvent.click(box('Split at Chương 4: Tên và chữ'));
    await userEvent.click(await screen.findByRole('button', { name: 'End the heading after Tên' }));
    expect(box('Split at Chương 4: Tên').checked).toBe(true);
    const title = screen.getByRole('textbox', { name: 'Title of the first chapter' });
    await userEvent.clear(title);
    expect(screen.getByText('Give the first chapter a title.')).toBeTruthy();
    await userEvent.click(splitButton());
    expect(screen.queryByRole('alertdialog')).toBeNull();
    await userEvent.type(title, 'Lời tựa');
    await userEvent.click(box('Exclude from narration'));
    await userEvent.click(splitButton());
    await confirm('Cancel');
    expect(f.mock.calls.some(([u]) => String(u).endsWith('/split-bulk'))).toBe(false);
    await userEvent.click(splitButton());
    await confirm('Split');
    expect(await screen.findByText(/Created 3 chapters/)).toBeTruthy();
    expect(bodyOf(f, '/split-bulk')).toEqual({
      cuts: [
        { chapter: 'c1', cuts: [{ paragraph: 1, offset: 0, headingEnd: 13, text: 'Chương 1', hash: 'h1' }, { paragraph: 2, offset: 0, headingEnd: 13, text: 'Chương 2', hash: 'h2' }] },
        { chapter: 'c2', cuts: [{ paragraph: 4, offset: 4, headingEnd: 17, text: 'Chương 4', hash: 'h4' }] },
      ],
      first: { title: 'Lời tựa', excluded: false, openingPages: true },
    });
    // The review stays, searches again and offers Undo; the choices are used up and the notice is answered.
    expect(await screen.findByRole('button', { name: 'Undo last split' })).toBeTruthy();
    await waitFor(() => expect(scans(f)).toBe(2));
    expect(await screen.findByText(/Found 3, 2 selected/)).toBeTruthy();
    expect(localStorage.getItem('audiobook.chapterCheck.b1')).toBe('done');
    expect(sessionStorage.getItem('audiobook.openingTitle.b1')).toBeNull();
    expect(document.activeElement).toBe(splitButton());
  });

  it('keeps the choices and the typed title when it is closed', async () => {
    await review();
    await screen.findByText('Found 3, 2 selected');
    await userEvent.click(box('Split at Chương 2: Tên'));
    await userEvent.type(screen.getByRole('textbox', { name: 'Title of the first chapter' }), '!');
    await userEvent.keyboard('{Escape}');
    expect(region()).toBeNull();
    await choose('Book actions', 'Chapter numbers');
    expect(screen.getByText('Found 3, 1 selected')).toBeTruthy();
    expect((screen.getByRole('textbox', { name: 'Title of the first chapter' }) as HTMLInputElement).value).toBe('Phần mở đầu!');
    expect(sessionStorage.getItem('audiobook.openingTitle.b1')).toBe('Phần mở đầu!'); // survives a reload
  });

  it('is one tab stop per list, moved through with the arrow keys', async () => {
    await review();
    await screen.findByText('Found 3, 2 selected');
    const first = box('Split at Chương 1: Tên');
    expect(first.tabIndex).toBe(0);
    first.focus();
    await userEvent.keyboard('{ArrowDown}');
    expect(document.activeElement).toBe(box('Split at Chương 2: Tên'));
    await userEvent.keyboard(' ');
    expect(box('Split at Chương 2: Tên').checked).toBe(false);
    await userEvent.keyboard('{Home}');
    expect(document.activeElement).toBe(box('All headings in Dế Mèn'));
    expect(screen.getByText('Choose a heading to see its place in the text.')).toBeTruthy();
    await userEvent.keyboard('{ArrowUp}{End}');
    expect(document.activeElement).toBe(box('Split at Chương 4: Tên và chữ'));
    const end = await screen.findByRole('button', { name: 'End the heading after chữ' });
    end.focus();
    await userEvent.keyboard('{ArrowLeft}{ArrowLeft}{Enter}');
    expect(box('Split at Chương 4: Tên')).toBeTruthy();
    // Clicking a row, away from its checkbox, shows its place and ticks nothing.
    await userEvent.click(within(screen.getByTestId('heading-scroller')).getByTitle('Chương 1: Tên'));
    expect(await screen.findByRole('button', { name: 'End the heading after Chương 1:' })).toBeTruthy();
    expect(box('Split at Chương 1: Tên').checked).toBe(true);
  });

  it('says when the text of a heading changed or cannot be loaded', async () => {
    await review({ '/api/studio/books/b1/chapters/c1': { ...(texts['/api/studio/books/b1/chapters/c1'] as object), paragraphs: paragraphs('Bìa', 'Khác') }, '/api/studio/books/b1/chapters/c2': refuse(500, 'no text') });
    expect(await screen.findByText('This text has changed. Search again.')).toBeTruthy();
    box('Split at Chương 4: Tên và chữ').focus();
    expect((await screen.findByRole('alert')).textContent).toBe('no text');
  });

  it('explains a bad pattern next to the field and keeps what was found', async () => {
    let answer: unknown = scanBody;
    const f = await review({ 'POST /api/studio/books/b1/scan': () => (typeof answer === 'function' ? (answer as () => unknown)() : answer) });
    await screen.findByText('Found 3, 2 selected');
    const field = screen.getByRole('textbox', { name: 'Chapter number pattern' });
    await userEvent.clear(field);
    await userEvent.type(field, '({Enter}');
    expect(screen.getByRole('alert').textContent).toBe('Invalid pattern');
    expect(scans(f)).toBe(1);
    answer = refuse(400, 'pattern matches empty text');
    await userEvent.clear(field);
    await userEvent.type(field, 'x*{Enter}');
    expect((await screen.findByRole('alert')).textContent).toBe('pattern matches empty text');
    expect(screen.getByText('Found 3, 2 selected')).toBeTruthy();
    expect(localStorage.getItem('audiobook.numberPattern.b1')).toBeNull();
    answer = { chapters: [], first: { id: 'c1', heading: '' } };
    await userEvent.clear(field);
    await userEvent.type(field, 'Hồi (\\d+)');
    await userEvent.click(screen.getByRole('button', { name: 'Search' }));
    expect(await screen.findByText('Found 0, 0 selected')).toBeTruthy();
    expect(localStorage.getItem('audiobook.numberPattern.b1')).toBe('Hồi (\\d+)');
  });

  it('shows a refused split and changes nothing', async () => {
    await review({ 'POST /api/studio/books/b1/split-bulk': refuse(409, 'the text of a chapter changed since the search; search again') });
    await screen.findByText('Found 3, 2 selected');
    await userEvent.click(splitButton());
    await confirm('Split');
    expect((await screen.findByRole('alert')).textContent).toContain('search again');
    expect(await screen.findByText('Found 3, 2 selected')).toBeTruthy();
    expect(localStorage.getItem('audiobook.chapterCheck.b1')).toBeNull();
  });

  it('searches again by itself when the text was not the one shown', async () => {
    const f = await review({ 'POST /api/studio/books/b1/split-bulk': refuse(409, 'search again') });
    await screen.findByText('Found 3, 2 selected');
    await userEvent.click(box('Split at Chương 2: Tên'));
    await userEvent.click(splitButton());
    await confirm('Split');
    await waitFor(() => expect(scans(f)).toBe(2));
    expect(await screen.findByText('Found 3, 1 selected')).toBeTruthy();
  });

  it('does not hang when an undo that stopped a search is refused', async () => {
    let slow = true;
    const f = await review({
      '/api/studio/books/b1': detail({ undoSplit: true }),
      'POST /api/studio/books/b1/scan': (init?: RequestInit) => (slow ? new Promise((_, no) => init?.signal?.addEventListener('abort', () => no(new DOMException('stopped', 'AbortError')))) : scanBody),
      'POST /api/studio/books/b1/split-bulk/undo': refuse(409, 'narration is running'),
    });
    await waitFor(() => expect(scans(f)).toBe(1));
    slow = false;
    await userEvent.click(screen.getByRole('button', { name: 'Undo last split' }));
    await confirm('Undo');
    expect((await screen.findByRole('alert')).textContent).toBe('narration is running');
    expect(await screen.findByText('Found 3, 2 selected')).toBeTruthy();
  });

  it('does not offer a heading again that the author did not want, in the same tab', async () => {
    let split = false;
    const left = { ...scanBody, chapters: [{ id: 'n1', matches: [match(2, { paragraph: 4 })] }] };
    const chapters = [chapter('c1', 'Dế Mèn'), chapter('n1', 'Chương 1: Tên'), ...detail().chapters.slice(1)];
    const routes = {
      '/api/studio/books/b1': () => (split ? detail({ chapters }) : detail()),
      'POST /api/studio/books/b1/scan': () => (split ? left : scanBody),
      'POST /api/studio/books/b1/split-bulk': () => {
        split = true;
        return { created: 1, skipped: 0 };
      },
    };
    await review(routes);
    await screen.findByText('Found 3, 2 selected');
    await userEvent.click(box('Split at Chương 2: Tên'));
    await userEvent.click(splitButton());
    await confirm('Split');
    expect(await screen.findByText(/Found 1, 0 selected/)).toBeTruthy();
    cleanup(); // a reload
    await review(routes);
    expect(await screen.findByText('Found 1, 0 selected')).toBeTruthy();
  });

  it('undoes the last split after confirming and keeps the focus', async () => {
    let undoSplit = true;
    await review({
      '/api/studio/books/b1': () => detail({ undoSplit, chapters: undoSplit ? detail().chapters : detail().chapters.slice(0, 2) }),
      'POST /api/studio/books/b1/split-bulk/undo': () => {
        undoSplit = false;
        return { restored: 1, skipped: 0 };
      },
    });
    await userEvent.click(await screen.findByRole('button', { name: 'Undo last split' }));
    await confirm('Cancel');
    await userEvent.click(screen.getByRole('button', { name: 'Undo last split' }));
    await confirm('Undo');
    expect(await screen.findByText(/Restored the chapters from before the last split/)).toBeTruthy();
    await waitFor(() => expect(document.activeElement).toBe(region()));
  });

  it('reports chapters the undo had to leave alone', async () => {
    await review({ '/api/studio/books/b1': detail({ undoSplit: true }), 'POST /api/studio/books/b1/split-bulk/undo': { restored: 2, skipped: 1 } });
    await userEvent.click(await screen.findByRole('button', { name: 'Undo last split' }));
    await confirm('Undo');
    expect(await screen.findByText(/Restored 2 chapters; 1 had changed since and were left alone/)).toBeTruthy();
  });

  it('waits while narration runs, and says that audio becomes outdated', async () => {
    await review({
      '/api/studio/books/b1': detail({ undoSplit: true }),
      '/api/studio/books/b1/narration': { job: { state: 'running', bookId: 'b1', chapterId: 'c1' }, chapters: [{ id: 'c1', state: 'ready', parts: 1, durationSeconds: 5 }] },
    });
    expect(await screen.findByText(/Narration is running; splitting chapters waits/)).toBeTruthy();
    expect(await screen.findByText('The audio of 1 chapter becomes outdated.')).toBeTruthy();
    await userEvent.click(splitButton());
    await userEvent.click(screen.getByRole('button', { name: 'Undo last split' }));
    expect(screen.queryByRole('alertdialog')).toBeNull();
  });

  it('uses its own Escape only when nothing nearer needs it', async () => {
    await review();
    await screen.findByText('Found 3, 2 selected');
    await userEvent.click(splitButton());
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(region()).toBeTruthy();
    screen.getByRole('textbox', { name: 'Chapter number pattern' }).focus();
    await userEvent.keyboard('{Escape}');
    expect(region()).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Book actions' }));
  });
});

describe('the review and the rest of the page', () => {
  it('opens at one Chapter from its row', async () => {
    page();
    await screen.findByText('2 chapters may be joined to others.');
    expect((await openMenu('Actions for Chương 3: Ba')).queryByRole('menuitem', { name: /Split at headings/ })).toBeNull();
    await userEvent.keyboard('{Escape}');
    await choose('Actions for Dế Mèn', 'Split at headings (2)…');
    expect(region()).toBeTruthy();
    expect(box('Split at Chương 1: Tên').tabIndex).toBe(0);
  });

  it('keeps an open paragraph editor and does not cut the text under it', async () => {
    page({}, '/books/b1/chapters/c1');
    await userEvent.click((await screen.findAllByRole('button', { name: 'Edit' }))[1]);
    await userEvent.type(screen.getByRole('textbox', { name: 'Paragraph text' }), ' typed');
    await choose('Book actions', 'Chapter numbers');
    expect(await screen.findByText(/A paragraph is still being edited/)).toBeTruthy();
    fireEvent.keyDown(document.body, { key: 'ArrowDown', altKey: true }); // moves between Chapters outside the review only
    await userEvent.click(within(region()!).getByRole('button', { name: 'Back' }));
    const editor = screen.getByRole('textbox', { name: 'Paragraph text' }) as HTMLTextAreaElement;
    expect(editor.value).toBe('Chương 1: Tên typed');
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    await choose('Book actions', 'Chapter numbers');
    expect(screen.queryByText(/A paragraph is still being edited/)).toBeNull();
  });

  describe('with a paragraph being typed behind it', () => {
    const chapterPath = '/books/b1/chapters/c1';
    const editor = () => screen.queryByRole<HTMLTextAreaElement>('textbox', { name: 'Paragraph text' });
    async function typed(routes: Record<string, unknown> = {}) {
      page(routes, chapterPath);
      await userEvent.click((await screen.findAllByRole('button', { name: 'Edit' }))[1]);
      await userEvent.type(editor()!, ' typed');
      await choose('Book actions', 'Chapter numbers');
      await screen.findByText(/A paragraph is still being edited/);
    }

    it('gives the shortcuts of the tabs nothing to act on', async () => {
      await typed();
      for (const key of [{ key: 'w', code: 'KeyW' }, { key: 'ArrowLeft' }, { key: 'ArrowRight' }, { key: 'ArrowDown' }, { key: 'ArrowUp' }]) {
        fireEvent.keyDown(region()!, { ...key, altKey: true });
      }
      await userEvent.click(within(region()!).getByRole('button', { name: 'Back' }));
      expect(editor()?.value).toBe('Chương 1: Tên typed');
      fireEvent.keyDown(document.body, { key: 'w', code: 'KeyW', altKey: true }); // and works again without the review
      expect(editor()).toBeNull();
    });

    it("keeps it through the browser's Back and Forward", async () => {
      await typed();
      await historyGo(-1);
      expect(region()).toBeNull();
      expect(editor()?.value).toBe('Chương 1: Tên typed');
      await historyGo(1);
      expect(region()).toBeTruthy();
      expect(editor()?.value).toBe('Chương 1: Tên typed');
    });

    it('asks before it leaves for the Books list or another Chapter, and on a reload', async () => {
      await typed();
      const reload = new Event('beforeunload', { cancelable: true });
      window.dispatchEvent(reload);
      expect(reload.defaultPrevented).toBe(true);
      const leave = screen.getByRole('link', { name: 'All books' });
      await userEvent.click(leave);
      await confirm('Cancel');
      expect(region()).toBeTruthy();
      expect(editor()?.value).toBe('Chương 1: Tên typed');
      await choose('Book actions', 'Preview');
      await confirm('Cancel');
      expect(editor()?.value).toBe('Chương 1: Tên typed');
      await userEvent.click(leave);
      await confirm('Discard');
      expect(screen.queryByRole('link', { name: 'All books' })).toBeNull();
    });
  });

  it("closes with the browser's Back, keeps the choices, and a second Escape does not leave the Book", async () => {
    await review();
    await screen.findByText('Found 3, 2 selected');
    await userEvent.click(box('Split at Chương 2: Tên'));
    await historyGo(-1);
    expect(region()).toBeNull();
    expect(screen.getByRole('link', { name: 'Dế Mèn' })).toBeTruthy();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Book actions' }));
    await historyGo(1);
    expect(screen.getByText('Found 3, 1 selected')).toBeTruthy();
    fireEvent.keyDown(region()!, { key: 'Escape' });
    if (region()) fireEvent.keyDown(region()!, { key: 'Escape' });
    await waitFor(() => expect(region()).toBeNull());
    expect(screen.getByRole('link', { name: 'Dế Mèn' })).toBeTruthy();
  });

  it('stays open when an undo removes the Chapter behind it, and does not go back to that Chapter', async () => {
    let undone = false;
    const made = chapter('n1', 'Chương 1: Tên');
    page(
      {
        '/api/studio/books/b1': () => (undone ? detail() : detail({ undoSplit: true, chapters: [...detail().chapters, made] })),
        '/api/studio/books/b1/chapters/n1': () => (undone ? refuse(404, 'not found')() : { id: 'n1', title: made.title, excluded: false, paragraphs: paragraphs('Chương 1: Tên') }),
        'POST /api/studio/books/b1/split-bulk/undo': () => {
          undone = true;
          return { restored: 1, skipped: 0 };
        },
      },
      '/books/b1/chapters/n1'
    );
    await screen.findByRole('textbox', { name: 'Chapter title' });
    await choose('Book actions', 'Chapter numbers');
    await userEvent.click(await screen.findByRole('button', { name: 'Undo last split' }));
    await confirm('Undo');
    await screen.findByText(/Restored the chapters/);
    await waitFor(() => expect(screen.queryByRole('textbox', { name: 'Chapter title', hidden: true })).toBeNull());
    expect(region()).toBeTruthy();
    await userEvent.click(within(region()!).getByRole('button', { name: 'Back' }));
    expect(await screen.findByText('Select a chapter to read and edit it.')).toBeTruthy();
  });

  it('never shares the page with the drawer', async () => {
    await review();
    await choose('Book actions', 'Export');
    expect(region()).toBeNull();
    await choose('Book actions', 'Chapter numbers');
    expect(region()).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Close/ })).toBeNull();
  });

  it('searches again when the Chapters change', async () => {
    let book = detail();
    const f = page({ '/api/studio/books/b1': () => book, 'PATCH /api/studio/books/b1/chapters': 204 });
    await screen.findByText('2 chapters may be joined to others.');
    book = detail({ chapters: [chapter('c1', 'Dế Mèn'), { ...chapter('c2', 'Chương 3: Ba'), paragraphCount: 10 }, chapter('c3', 'Chương 5: Năm')] });
    await choose('Actions for Chương 3: Ba', 'Exclude');
    await waitFor(() => expect(scans(f)).toBe(2), { timeout: 2000 });
    expect(await screen.findByText('2 chapters may be joined to others.')).toBeTruthy();
  });

  it('still lists the gaps with the filter', async () => {
    page();
    await screen.findByRole('link', { name: 'Dế Mèn' });
    await choose(/^Filter/, 'Number gaps');
    expect(screen.getByText('Missing 4')).toBeTruthy();
  });
});

describe('splitting before the front pages are handled', () => {
  const front = { pages: [{ id: 'c3', kind: 'information', snippet: 'Tác giả' }], details: [] };

  it('keeps offering the front pages, and not the headings again', async () => {
    let split = false;
    const f = page({
      '/api/studio/books/b1': () => (split ? detail({ chapters: [chapter('n1', 'Chương 1: Tên'), chapter('n2', 'Chương 2: Tên'), chapter('c3', 'Thông tin')] }) : detail()),
      'POST /api/studio/books/b1/scan': () => (split ? { chapters: [], first: { id: 'c1', heading: '' }, front } : { ...scanBody, front }),
      'POST /api/studio/books/b1/split-bulk': () => {
        split = true;
        return { created: 2 };
      },
    });
    await userEvent.click(await screen.findByRole('button', { name: 'Review' }));
    await userEvent.click(splitButton());
    await confirm('Split');
    await waitFor(() => expect(scans(f)).toBeGreaterThan(1));
    await userEvent.click(screen.getByRole('button', { name: 'Back' }));
    expect(await screen.findByText(/Front page found\./)).toBeTruthy();
    expect(screen.queryByText(/joined to others/)).toBeNull();
  });
});

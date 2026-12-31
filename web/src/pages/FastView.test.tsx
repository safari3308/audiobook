import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { rememberFind } from '../lib/chapterSearch';
import { FAST_VIEW_MIN_CHARS, FAST_VIEW_MIN_PARAGRAPHS } from '../lib/fastView';
import { chapterServer, findEditor, place, write } from '../test/editor';
import { routeFetch } from '../test/helpers';
import { renderStudio } from '../test/studio';

const stat = (id: string, title: string, extra = {}) => ({
  id,
  title,
  excluded: false,
  paragraphCount: 3,
  characterCount: 100,
  ...extra,
});

const detail = {
  id: 'b1',
  title: 'Test Book',
  author: '',
  language: 'en',
  voice: 'v',
  speed: 1,
  sourceFormat: 'txt',
  sourceFileName: 'a.txt',
  hasCover: false,
  chapterCount: 2,
  createdAt: '',
  updatedAt: '1',
  undoSplit: false,
  contributors: [],
  credits: '',
  chapters: [stat('c1', 'Huge Chapter'), stat('c2', 'Small Chapter')],
};

const makeParagraphs = (count: number, label = (i: number) => `Paragraph ${i + 1}.`) =>
  Array.from({ length: count }, (_, i) => ({
    kind: 'text' as const,
    sentences: [{ id: `s${i}`, text: label(i) }],
  }));

const tts = {
  reachable: true,
  ffmpeg: true,
  voices: [{ id: 'v', name: 'v', gender: 'male', description: '', languages: ['en'] }],
};
const base = '/api/studio/books/b1/chapters/c1';
const other = '/api/studio/books/b1/chapters/c2';

beforeEach(() => {
  activateLocale('en');
  sessionStorage.clear();
  rememberFind('b1', { pattern: '', open: false });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

function setup(
  chapter: Record<string, unknown>,
  extraRoutes: Record<string, unknown> = {},
  path: string | { pathname: string; state: unknown } = '/books/b1/chapters/c1',
) {
  const server = chapterServer(base, {
    id: 'c1',
    title: 'Huge Chapter',
    paragraphs: makeParagraphs(FAST_VIEW_MIN_PARAGRAPHS),
    ...chapter,
  });
  const fetchMock = routeFetch({
    '/api/studio/tts?lang=en': tts,
    '/api/studio/books/b1/narration': { job: null, chapters: [] },
    '/api/studio/books/b1': detail,
    'POST /api/studio/books/b1/scan': { chapters: [], first: { id: '', heading: '' } },
    [other]: {
      id: 'c2',
      title: 'Small Chapter',
      excluded: false,
      headingTitle: false,
      version: '1',
      paragraphs: makeParagraphs(2, (i) => `Small ${i + 1}.`),
    },
    ...server.routes,
    ...extraRoutes,
  });
  renderStudio(path);
  return { server, fetchMock };
}

describe('Studio Large-Chapter Fast View', () => {
  it('opens chapters below the threshold in the normal Tiptap editor', async () => {
    setup({ paragraphs: makeParagraphs(FAST_VIEW_MIN_PARAGRAPHS - 1) });
    await findEditor();
    expect(screen.queryByTestId('fast-view-banner')).toBeNull();
    expect(screen.queryByTestId('fast-chapter-view')).toBeNull();
  });

  it('opens chapters at the paragraph threshold in Fast View without mounting Tiptap', async () => {
    setup({ paragraphs: makeParagraphs(FAST_VIEW_MIN_PARAGRAPHS) });
    const banner = await screen.findByTestId('fast-view-banner');
    expect(banner.textContent).toContain('400 paragraphs');
    expect(screen.getByTestId('fast-chapter-view')).toBeTruthy();
    expect(screen.queryByRole('textbox', { name: 'Chapter text' })).toBeNull();

    // Pressing Enter in the title line is a safe no-op when Tiptap is not mounted.
    const titleBox = screen.getByRole('textbox', { name: 'Chapter title' });
    fireEvent.keyDown(titleBox, { key: 'Enter' });
    expect(screen.getByTestId('fast-chapter-view')).toBeTruthy();
  });

  it('opens chapters at the character threshold in Fast View', async () => {
    setup({ paragraphs: makeParagraphs(1, () => 'x'.repeat(FAST_VIEW_MIN_CHARS)) });
    const banner = await screen.findByTestId('fast-view-banner');
    expect(banner.textContent).toContain('1 paragraph');
    expect(banner.textContent).toContain('80,000 characters');
    expect(screen.getByTestId('fast-chapter-view')).toBeTruthy();
    expect(screen.queryByRole('textbox', { name: 'Chapter text' })).toBeNull();
  });

  it('opens FindRow via Search & split, debounces matches, and runs Split at all matches', async () => {
    const paragraphs = makeParagraphs(FAST_VIEW_MIN_PARAGRAPHS, (i) =>
      i === 5 || i === 10 ? `Chapter ${i}` : `Body line ${i}.`,
    );
    const { fetchMock } = setup(
      { paragraphs },
      {
        [`POST ${base}/split-many`]: () => ({
          created: [{ id: 'c2', title: 'Chapter 5' }],
          skipped: 0,
        }),
      },
    );

    const banner = await screen.findByTestId('fast-view-banner');
    await userEvent.click(within(banner).getByRole('button', { name: 'Search & split' }));

    const searchInput = screen.getByRole('searchbox', { name: 'Search paragraphs (regular expression)' });
    expect(document.activeElement).toBe(searchInput);

    await userEvent.type(searchInput, '^Chapter');
    // While debouncing, "No matches" must not flash.
    expect(screen.queryByText('No matches')).toBeNull();
    const splitAllBtn = await screen.findByRole('button', { name: 'Split at all matches (2)' }, { timeout: 2000 });
    await userEvent.click(splitAllBtn);

    const dialog = await screen.findByRole('alertdialog');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Split' }));

    // Navigates to newly created smaller chapter, which mounts Tiptap automatically.
    await findEditor();
    expect(screen.queryByTestId('fast-chapter-view')).toBeNull();
    const calls = fetchMock.mock.calls.filter(([u, i]) => i?.method === 'POST' && String(u).endsWith('/split-many'));
    expect(calls).toHaveLength(1);
    expect(JSON.parse(String(calls[0][1]?.body))).toEqual({ paragraphs: [5, 10] });
  });

  it('splits at an individual paragraph via Split chapter here and respects guards', async () => {
    const { fetchMock } = setup(
      { paragraphs: makeParagraphs(FAST_VIEW_MIN_PARAGRAPHS) },
      {
        [`POST ${base}/split-at`]: () => ({ id: 'c2', title: 'Paragraph 2.' }),
      },
    );

    await screen.findByTestId('fast-chapter-view');
    // Row 0 is the first non-empty paragraph with readAloud=false, so it must not have a split button.
    const row0 = document.querySelector('[data-index="0"]') as HTMLElement;
    expect(within(row0).queryByRole('button', { name: 'Split chapter here' })).toBeNull();

    const row1 = document.querySelector('[data-index="1"]') as HTMLElement;
    await userEvent.click(within(row1).getByRole('button', { name: 'Split chapter here' }));

    await findEditor();
    const calls = fetchMock.mock.calls.filter(([u, i]) => i?.method === 'POST' && String(u).endsWith('/split-at'));
    expect(calls).toHaveLength(1);
    expect(JSON.parse(String(calls[0][1]?.body))).toEqual({
      base: '1',
      paragraph: 1,
      text: 'Paragraph 2.',
      before: '',
    });
  });

  it('allows splitting at row 0 when readAloud is true', async () => {
    setup({
      headingTitle: true,
      paragraphs: [
        { kind: 'heading', sentences: [{ id: 'h', text: 'Spoken Title' }] },
        ...makeParagraphs(FAST_VIEW_MIN_PARAGRAPHS),
      ],
    });
    await screen.findByTestId('fast-chapter-view');
    const row0 = document.querySelector('[data-index="0"]') as HTMLElement;
    expect(within(row0).getByRole('button', { name: 'Split chapter here' })).toBeTruthy();
  });

  it('hides split buttons on Introduction chapters', async () => {
    setup({
      kind: 'introduction',
      paragraphs: makeParagraphs(FAST_VIEW_MIN_PARAGRAPHS),
    });
    await screen.findByTestId('fast-chapter-view');
    expect(screen.queryByRole('button', { name: 'Split chapter here' })).toBeNull();
  });

  it('switches to full editor, flushes pending edits before switching back, and stays on save failure', async () => {
    const { server } = setup({ paragraphs: makeParagraphs(FAST_VIEW_MIN_PARAGRAPHS) });
    const banner = await screen.findByTestId('fast-view-banner');
    await userEvent.click(within(banner).getByRole('button', { name: 'Open full editor' }));

    const editor = await findEditor();
    expect(screen.getByTestId('full-editor-banner')).toBeTruthy();

    // Fail flush: must stay in full editor with an error message.
    server.down = true;
    place(editor, 0);
    write(editor, ' edited');
    await userEvent.click(screen.getByRole('button', { name: 'Switch back to Fast View' }));
    await waitFor(() => expect(screen.getByText(/Not saved yet, so nothing was done/)).toBeTruthy());
    expect(screen.getByRole('textbox', { name: 'Chapter text' })).toBeTruthy();

    // Allow save: flushes and returns to Fast View.
    server.down = false;
    await userEvent.click(screen.getByRole('button', { name: 'Switch back to Fast View' }));
    await screen.findByTestId('fast-chapter-view');
    expect(server.calls.length).toBeGreaterThan(0);

    // Navigating away and back starts in Fast View again.
    await userEvent.click(screen.getByRole('button', { name: 'Open full editor' }));
    await findEditor();
    await userEvent.click(screen.getByRole('link', { name: 'Small Chapter' }));
    await screen.findByText('Small 1.');
    await userEvent.click(screen.getByRole('link', { name: 'Huge Chapter' }));
    await screen.findByTestId('fast-chapter-view');
  });

  it('keeps Tiptap mounted when editing a 399-paragraph chapter past the threshold', async () => {
    setup({ paragraphs: makeParagraphs(FAST_VIEW_MIN_PARAGRAPHS - 1) });
    const editor = await findEditor();
    place(editor, 0);
    act(() => {
      editor.commands.splitBlock();
    });
    await waitFor(() => expect(editor.state.doc.childCount).toBe(FAST_VIEW_MIN_PARAGRAPHS));
    expect(screen.getByRole('textbox', { name: 'Chapter text' })).toBeTruthy();
    expect(screen.queryByTestId('fast-chapter-view')).toBeNull();
    expect(screen.getByTestId('full-editor-banner')).toBeTruthy();
  });

  it('focuses the chapter column on arrival into a large chapter so Cmd/Ctrl+F opens FindRow', async () => {
    setup(
      {
        headingTitle: true,
        paragraphs: [
          { kind: 'heading', sentences: [{ id: 'h', text: 'Spoken Title' }] },
          ...makeParagraphs(FAST_VIEW_MIN_PARAGRAPHS),
        ],
      },
      {},
      { pathname: '/books/b1/chapters/c1', state: { arrived: true, split: true } },
    );
    await screen.findByTestId('fast-chapter-view');
    const column = screen.getByTestId('chapter-text');
    expect(document.activeElement).toBe(column);

    fireEvent.keyDown(column, { key: 'f', ctrlKey: true });
    expect(await screen.findByRole('searchbox', { name: 'Search paragraphs (regular expression)' })).toBeTruthy();
  });
});

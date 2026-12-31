import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Route, Routes } from 'react-router-dom';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { useSeriesNeighbors } from '../hooks/useSeriesNeighbors';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { FakeAudio } from '../test/fakeAudio';
import { choose, renderStudio } from '../test/studio';
import { BooksPage } from './BooksPage';
import { LibraryPage } from './LibraryPage';
import { ListenBookPage } from './ListenBookPage';
import { ListenPage } from './ListenPage';
import { ReadingPage } from './ReadingPage';

beforeEach(() => {
  localStorage.clear();
  activateLocale('en');
  FakeAudio.instances = [];
  vi.stubGlobal('Audio', FakeAudio);
  vi.stubGlobal('caches', undefined);
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(() => vi.unstubAllGlobals());

const seriesLibrary = [
  { id: 's2', title: 'Book Two', author: 'A', language: 'en', series: 'Saga', seriesIndex: 2, durationSeconds: 120, publishedAt: '', chapterCount: 2 },
  { id: 's1', title: 'Book One', author: 'A', language: 'en', series: 'Saga', seriesIndex: 1, durationSeconds: 100, publishedAt: '', chapterCount: 2 },
  { id: 'solo', title: 'Solo Book', author: 'B', language: 'en', durationSeconds: 60, publishedAt: '', chapterCount: 1 },
];

describe('Series navigation across Studio and Hosting', () => {
  it('filters and groups books by series on Studio BooksPage', async () => {
    routeFetch({
      '/api/studio/books': [
        { id: 'b2', title: 'Vol Two', author: 'A', language: 'en', sourceFormat: 'epub', sourceFileName: '2.epub', hasCover: false, voice: '', speed: 1, series: 'Saga', seriesIndex: 2, chapterCount: 3, createdAt: '', updatedAt: '' },
        { id: 'b1', title: 'Vol One', author: 'A', language: 'en', sourceFormat: 'epub', sourceFileName: '1.epub', hasCover: false, voice: '', speed: 1, series: 'Saga', seriesIndex: 1, chapterCount: 2, createdAt: '', updatedAt: '' },
        { id: 'b3', title: 'Standalone', author: 'B', language: 'en', sourceFormat: 'epub', sourceFileName: 's.epub', hasCover: false, voice: '', speed: 1, chapterCount: 1, createdAt: '', updatedAt: '' },
      ],
      '/api/studio/tts/status': { ok: true, api: 'audiobook', voices: [] },
      '/api/studio/books/b1/narration': { chapters: [] },
      '/api/studio/books/b2/narration': { chapters: [] },
      '/api/studio/books/b3/narration': { chapters: [] },
    });
    renderWithProviders(<BooksPage locale="en" onLocaleChange={() => {}} />);
    expect(await screen.findByText('Vol One')).toBeTruthy();

    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Filter by series' }), 'Saga');
    const links = screen.getAllByRole('link').map((a) => a.textContent);
    expect(links).toEqual(['Vol One', 'Vol Two']);

    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Filter by series' }), '');
    await userEvent.click(screen.getByRole('checkbox', { name: 'Group by series' }));
    expect(screen.getByText('Saga', { selector: 'span' })).toBeTruthy();
    expect(screen.getByText('Standalone', { selector: 'span' })).toBeTruthy();
  });

  it('shows series badge and filters LibraryPage by clicked series', async () => {
    routeFetch({ '/api/library': seriesLibrary });
    renderWithProviders(<LibraryPage />);
    expect(await screen.findByRole('link', { name: /Solo Book/ })).toBeTruthy();

    await userEvent.click(screen.getByRole('button', { name: 'Saga #2' }));
    expect(await screen.findByText('Series: Saga')).toBeTruthy();
    expect(screen.queryByRole('link', { name: /Solo Book/ })).toBeNull();
    const list = within(screen.getByRole('list'));
    expect(list.getAllByRole('link').map((a) => a.textContent)).toEqual([
      expect.stringContaining('Book One'),
      expect.stringContaining('Book Two'),
    ]);

    await userEvent.click(screen.getByRole('button', { name: 'Show all books' }));
    expect(await screen.findByRole('link', { name: /Solo Book/ })).toBeTruthy();
  });

  it('shows previous and next book links on ListenBookPage', async () => {
    routeFetch({
      '/api/library': seriesLibrary,
      '/api/library/books/s1': {
        id: 's1', title: 'Book One', author: 'A', language: 'en', voice: 'v', series: 'Saga', seriesIndex: 1,
        publishedAt: '', durationSeconds: 100,
        chapters: [{ id: 'c1', title: 'One', durationSeconds: 100, parts: [] }],
      },
    });
    renderWithProviders(
      <Routes>
        <Route path="books/:id" element={<ListenBookPage />} />
      </Routes>,
      '/books/s1',
    );
    expect(await screen.findByRole('link', { name: 'Saga #1' })).toBeTruthy();
    const nav = await screen.findByRole('navigation', { name: 'Series navigation' });
    expect(within(nav).getByRole('link', { name: /Next book/i }).getAttribute('href')).toBe('/books/s2');
    expect(within(nav).queryByRole('link', { name: /Previous book/i })).toBeNull();
  });

  it('shows Next book in series at the end of the final chapter only', async () => {
    routeFetch({
      '/api/library': seriesLibrary,
      '/api/library/books/s1': {
        id: 's1', title: 'Book One', author: 'A', language: 'en', voice: 'v', series: 'Saga', seriesIndex: 1,
        publishedAt: '', durationSeconds: 100,
        chapters: [
          { id: 'c1', title: 'First', durationSeconds: 0, parts: [], noAudio: 'never' },
          { id: 'c2', title: 'Last', durationSeconds: 0, parts: [], noAudio: 'never' },
        ],
      },
      '/api/library/books/s1/files/chapters/c1.json': { id: 'c1', paragraphs: [{ kind: 'text', sentences: [{ id: 'a', text: 'Hi.' }] }] },
      '/api/library/books/s1/files/chapters/c2.json': { id: 'c2', paragraphs: [{ kind: 'text', sentences: [{ id: 'b', text: 'End.' }] }] },
    });

    const first = renderWithProviders(
      <Routes>
        <Route path="books/:id/chapters/:cid" element={<ListenPage />} />
      </Routes>,
      '/books/s1/chapters/c1',
    );
    expect(await screen.findByText('Hi.')).toBeTruthy();
    expect(screen.queryByRole('link', { name: /Next book in series/i })).toBeNull();
    first.unmount();

    renderWithProviders(
      <Routes>
        <Route path="books/:id/chapters/:cid" element={<ListenPage />} />
      </Routes>,
      '/books/s1/chapters/c2',
    );
    expect(await screen.findByText('End.')).toBeTruthy();
    const nextLink = await screen.findByRole('link', { name: /Next book in series/i });
    expect(nextLink.getAttribute('href')).toBe('/books/s2');
  });

  it('shows Next book in series on ReadingPage for a finished book', async () => {
    routeFetch({
      '/api/library': seriesLibrary,
      '/api/progress': [
        {
          bookId: 's1',
          revision: 2,
          updatedAt: '2026-12-30T00:00:00Z',
          stopped: { chapterId: 'c2', part: 1, partSeconds: 50, sentenceId: 'x', sentenceIndex: 0 },
          interaction: { chapterId: 'c2', part: 1, partSeconds: 50, sentenceId: 'x', sentenceIndex: 0 },
          book: {
            chapterCount: 2,
            durationSeconds: 100,
            lastAudioChapterNumber: 2,
            audioLater: false,
            audioEndsForNow: false,
            stopped: { chapterNumber: 2, chapterTitle: 'Two', chapterDurationSeconds: 50, chapterSeconds: 50, bookSeconds: 100 },
            interaction: { chapterNumber: 2, chapterTitle: 'Two', chapterDurationSeconds: 50, chapterSeconds: 50, bookSeconds: 100 },
          },
        },
      ],
    });
    renderWithProviders(<ReadingPage />);
    const next = await screen.findByRole('link', { name: /Next book in series: Book Two/i });
    expect(next.getAttribute('href')).toBe('/books/s2');
  });

  it('hides Next book in series on ReadingPage when audioEndsForNow is true', async () => {
    routeFetch({
      '/api/library': seriesLibrary,
      '/api/progress': [
        {
          bookId: 's1',
          revision: 2,
          updatedAt: '2026-12-30T00:00:00Z',
          stopped: { chapterId: 'c1', part: 1, partSeconds: 50, sentenceId: 'x', sentenceIndex: 0 },
          interaction: { chapterId: 'c1', part: 1, partSeconds: 50, sentenceId: 'x', sentenceIndex: 0 },
          book: {
            chapterCount: 2,
            durationSeconds: 100,
            lastAudioChapterNumber: 1,
            audioLater: true,
            audioEndsForNow: true,
            stopped: { chapterNumber: 1, chapterTitle: 'One', chapterDurationSeconds: 50, chapterSeconds: 50, bookSeconds: 50 },
            interaction: { chapterNumber: 1, chapterTitle: 'One', chapterDurationSeconds: 50, chapterSeconds: 50, bookSeconds: 50 },
          },
        },
      ],
    });
    renderWithProviders(<ReadingPage />);
    expect(await screen.findByText('Book One')).toBeTruthy();
    expect(screen.queryByRole('link', { name: /Next book in series/i })).toBeNull();
  });

  it('clears stale series filter on BooksPage when the last book in that series is deleted', async () => {
    let books = [
      { id: 'b1', title: 'Only In Saga', author: 'A', language: 'en', sourceFormat: 'epub', sourceFileName: '1.epub', hasCover: false, voice: '', speed: 1, series: 'Saga', seriesIndex: 1, chapterCount: 2, createdAt: '', updatedAt: '' },
      { id: 'b2', title: 'Standalone', author: 'B', language: 'en', sourceFormat: 'epub', sourceFileName: '2.epub', hasCover: false, voice: '', speed: 1, chapterCount: 1, createdAt: '', updatedAt: '' },
    ];
    routeFetch({
      '/api/studio/books': () => books,
      'DELETE /api/studio/books/b1': () => {
        books = books.filter((b) => b.id !== 'b1');
        return 204;
      },
      '/api/studio/tts/status': { ok: true, api: 'audiobook', voices: [] },
      '/api/studio/books/b1/narration': { chapters: [] },
      '/api/studio/books/b2/narration': { chapters: [] },
    });
    renderWithProviders(<BooksPage locale="en" onLocaleChange={() => {}} />);
    expect(await screen.findByText('Only In Saga')).toBeTruthy();

    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Filter by series' }), 'Saga');
    expect(screen.queryByRole('link', { name: 'Standalone' })).toBeNull();

    await userEvent.click(screen.getByRole('button', { name: 'Actions for Only In Saga' }));
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Delete' }));
    await userEvent.click(await screen.findByRole('button', { name: 'Delete' }));

    expect(await screen.findByRole('link', { name: 'Standalone' })).toBeTruthy();
    expect(screen.queryByText('No books match your search.')).toBeNull();
  });

  it('clears stale neighbors immediately when useSeriesNeighbors switches book id', async () => {
    let resolveSecond!: (value: Response) => void;
    let call = 0;
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => {
        call += 1;
        if (call === 1) return new Response(JSON.stringify(seriesLibrary), { status: 200 });
        return await new Promise<Response>((res) => {
          resolveSecond = res;
        });
      }),
    );

    function Probe({ id, series, seriesIndex }: { id: string; series: string; seriesIndex: number }) {
      const { prev, next } = useSeriesNeighbors({ id, title: 'T', series, seriesIndex }, true, 'en');
      return <p data-testid="probe">{`${prev?.id ?? 'none'}:${next?.id ?? 'none'}`}</p>;
    }

    const { rerender } = renderWithProviders(<Probe id="s1" series="Saga" seriesIndex={1} />);
    await waitFor(() => expect(screen.getByTestId('probe').textContent).toBe('none:s2'));

    rerender(<Probe id="s2" series="Saga" seriesIndex={2} />);
    expect(screen.getByTestId('probe').textContent).toBe('none:none');

    resolveSecond(new Response(JSON.stringify(seriesLibrary), { status: 200 }));
    await waitFor(() => expect(screen.getByTestId('probe').textContent).toBe('s1:none'));
  });

  it('opens SplitBookDialog from BookPage Book actions menu and submits split request', async () => {
    let sentBody: unknown = null;
    routeFetch({
      '/api/studio/books/src': {
        id: 'src', title: 'Omnibus', author: 'A', language: 'en', sourceFormat: 'epub', sourceFileName: 'o.epub',
        hasCover: false, voice: 'v1', speed: 1, chapterCount: 2, createdAt: '', updatedAt: '',
        contributors: [], credits: '', undoSplit: false,
        chapters: [
          { id: 'c1', title: 'Q.1 - Ch 1', excluded: false, paragraphCount: 2, characterCount: 100 },
          { id: 'c2', title: 'Q.2 - Ch 1', excluded: false, paragraphCount: 2, characterCount: 150 },
        ],
      },
      '/api/studio/books/src/narration': { chapters: [{ id: 'c1', state: 'done', parts: 1 }, { id: 'c2', state: 'none', parts: 0 }] },
      '/api/studio/books/src/narration/storage': { cacheBytes: 0, audioBytes: 0, audioChapters: 1, chapters: {} },
      '/api/studio/tts/status': { ok: true, api: 'audiobook', voices: [] },
      '/api/studio/books/src/scan': { chapters: [], first: { id: 'c1', heading: '' } },
      'POST /api/studio/books/src/split-book': (init?: RequestInit) => {
        sentBody = JSON.parse(String(init?.body));
        return { books: [{ id: 'n1', title: 'Omnibus - Q.1', chapterCount: 1 }, { id: 'n2', title: 'Omnibus - Q.2', chapterCount: 1 }] };
      },
    });
    renderStudio('/books/src');
    await choose('Book actions', 'Split book…');
    expect(await screen.findByRole('dialog', { name: 'Split book' })).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Suggest from title prefixes' }));
    await userEvent.click(screen.getByRole('button', { name: 'Split book' }));
    expect(await screen.findByText('Created 2 books')).toBeTruthy();
    expect(sentBody).toEqual({
      parts: [
        { title: 'Omnibus - Q.1', startChapterId: 'c1', endChapterId: 'c1', series: 'Omnibus', seriesIndex: 1 },
        { title: 'Omnibus - Q.2', startChapterId: 'c2', endChapterId: 'c2', series: 'Omnibus', seriesIndex: 2 },
      ],
      skipLeaveOut: true,
      addIntroduction: true,
    });
  });
});

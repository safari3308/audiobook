import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { I18nProvider } from '@lingui/react';
import { i18n } from '@lingui/core';
import type { BookSummary } from '../api/books';
import type { BookRowStatus } from '../hooks/useBookStatuses';
import { activateLocale } from '../i18n';
import { BookList } from './BookList';

beforeEach(() => activateLocale('en'));

const makeBook = (over: Partial<BookSummary> = {}): BookSummary => ({
  id: 'b1',
  title: 'Alpha',
  author: 'Author A',
  language: 'en',
  sourceFormat: 'epub',
  sourceFileName: 'a.epub',
  hasCover: true,
  voice: '',
  speed: 1,
  chapterCount: 4,
  createdAt: '',
  updatedAt: '1',
  ...over,
});

function renderList(
  books: BookSummary[],
  statuses: Map<string, BookRowStatus> = new Map(),
  props: { search?: string; seriesFilter?: string; onDelete?: (b: BookSummary) => void } = {},
) {
  const onDelete = props.onDelete ?? vi.fn();
  const utils = render(
    <I18nProvider i18n={i18n}>
      <MemoryRouter>
        <BookList books={books} statuses={statuses} search={props.search} seriesFilter={props.seriesFilter} onDelete={onDelete} />
      </MemoryRouter>
    </I18nProvider>,
  );
  return { ...utils, onDelete };
}

const rowTitles = () =>
  screen
    .getAllByRole('row')
    .slice(1)
    .map((r) => within(r).getByRole('link').textContent);

describe('BookList', () => {
  it('sorts by Book, Language, Chapters, Narrated, and Published', async () => {
    const books = [
      makeBook({ id: 'b1', title: 'Charlie', author: 'Zed', language: 'vi', chapterCount: 2, hasCover: false }),
      makeBook({ id: 'b2', title: 'Alpha', author: 'Amy', language: 'en', chapterCount: 10 }),
      makeBook({ id: 'b3', title: 'Bravo', author: 'Ben', language: 'vi', chapterCount: 5 }),
      makeBook({ id: 'b4', title: 'Delta', author: 'Dan', language: 'en', chapterCount: 1 }),
    ];
    const statuses = new Map<string, BookRowStatus>([
      ['b1', { narrated: { done: 2, total: 2 }, published: 'published' }],
      ['b2', { narrated: { done: 1, total: 4 }, published: 'changed' }],
      ['b3', { narrated: { done: 0, total: 0 }, published: 'none' }],
      // b4 absent: still loading ('—')
    ]);
    renderList(books, statuses);

    // Default sort: Book title ascending.
    expect(rowTitles()).toEqual(['Alpha', 'Bravo', 'Charlie', 'Delta']);
    expect(screen.getByRole('columnheader', { name: 'Book' }).getAttribute('aria-sort')).toBe('ascending');

    // Toggle Book title descending.
    await userEvent.click(screen.getByRole('button', { name: 'Book' }));
    expect(rowTitles()).toEqual(['Delta', 'Charlie', 'Bravo', 'Alpha']);
    expect(screen.getByRole('columnheader', { name: 'Book' }).getAttribute('aria-sort')).toBe('descending');

    // Sort by Language (en before vi).
    await userEvent.click(screen.getByRole('button', { name: 'Language' }));
    expect(rowTitles().slice(0, 2)).toEqual(['Alpha', 'Delta']);

    // Sort by Chapters (asc then desc).
    await userEvent.click(screen.getByRole('button', { name: 'Chapters' }));
    expect(rowTitles()).toEqual(['Delta', 'Charlie', 'Bravo', 'Alpha']);
    await userEvent.click(screen.getByRole('button', { name: 'Chapters' }));
    expect(rowTitles()).toEqual(['Alpha', 'Bravo', 'Charlie', 'Delta']);

    // Sort by Narrated (ratio asc: missing -> 0/0 -> 1/4 -> 2/2).
    await userEvent.click(screen.getByRole('button', { name: 'Narrated' }));
    expect(rowTitles()).toEqual(['Delta', 'Bravo', 'Alpha', 'Charlie']);
    await userEvent.click(screen.getByRole('button', { name: 'Narrated' }));
    expect(rowTitles()).toEqual(['Charlie', 'Alpha', 'Bravo', 'Delta']);

    // Sort by Published (asc: unknown -> none -> changed -> published; desc reversed).
    await userEvent.click(screen.getByRole('button', { name: 'Published' }));
    expect(rowTitles()).toEqual(['Delta', 'Bravo', 'Alpha', 'Charlie']);
    await userEvent.click(screen.getByRole('button', { name: 'Published' }));
    expect(rowTitles()).toEqual(['Charlie', 'Alpha', 'Bravo', 'Delta']);
  });

  it('filters by title or author and renders empty-match state', () => {
    const books = [
      makeBook({ id: 'b1', title: 'Dune', author: 'Frank Herbert' }),
      makeBook({ id: 'b2', title: 'Foundation', author: 'Isaac Asimov' }),
    ];
    const { rerender } = renderList(books, new Map(), { search: 'asimov' });
    expect(rowTitles()).toEqual(['Foundation']);

    rerender(
      <I18nProvider i18n={i18n}>
        <MemoryRouter>
          <BookList books={books} statuses={new Map()} search="  dune " onDelete={vi.fn()} />
        </MemoryRouter>
      </I18nProvider>,
    );
    expect(rowTitles()).toEqual(['Dune']);

    rerender(
      <I18nProvider i18n={i18n}>
        <MemoryRouter>
          <BookList books={books} statuses={new Map()} search="no-match" onDelete={vi.fn()} />
        </MemoryRouter>
      </I18nProvider>,
    );
    expect(screen.getByText('No books match your search.')).toBeTruthy();
    expect(screen.queryByRole('table')).toBeNull();
  });

  it('folds Vietnamese diacritics and đ when searching', () => {
    const books = [
      makeBook({ id: 'b1', title: 'Dế Mèn', author: 'Tô Hoài', language: 'vi' }),
      makeBook({ id: 'b2', title: 'Đông Dương', author: 'Nguyễn Tuân', language: 'vi' }),
    ];
    const { rerender } = renderList(books, new Map(), { search: 'de men' });
    expect(rowTitles()).toEqual(['Dế Mèn']);

    rerender(
      <I18nProvider i18n={i18n}>
        <MemoryRouter>
          <BookList books={books} statuses={new Map()} search="to hoai" onDelete={vi.fn()} />
        </MemoryRouter>
      </I18nProvider>,
    );
    expect(rowTitles()).toEqual(['Dế Mèn']);

    rerender(
      <I18nProvider i18n={i18n}>
        <MemoryRouter>
          <BookList books={books} statuses={new Map()} search="dong" onDelete={vi.fn()} />
        </MemoryRouter>
      </I18nProvider>,
    );
    expect(rowTitles()).toEqual(['Đông Dương']);
  });

  it('preserves cover thumbnails, fallback placeholder, and Delete menu action', async () => {
    const books = [
      makeBook({ id: 'b1', title: 'With Cover', hasCover: true, updatedAt: '42' }),
      makeBook({ id: 'b2', title: 'No Cover', hasCover: false }),
    ];
    const { onDelete } = renderList(books);
    const img = document.querySelector('img');
    expect(img?.getAttribute('src')).toContain('/api/studio/books/b1/cover');

    await userEvent.click(screen.getByRole('button', { name: 'Actions for No Cover' }));
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Delete' }));
    expect(onDelete).toHaveBeenCalledTimes(1);
    expect(onDelete).toHaveBeenCalledWith(books[1]);
  });

  it('virtualizes large lists and resets scroll on search or sort change', async () => {
    const books = Array.from({ length: 120 }, (_, i) =>
      makeBook({ id: `b${i}`, title: `Book ${String(i + 1).padStart(3, '0')}`, chapterCount: i + 1 }),
    );
    const { rerender } = renderList(books);
    const scroller = screen.getByTestId('studio-books-scroller');
    // 120 rows at 68px each = 8160px total, but only a window around the 800px viewport is rendered.
    const renderedRows = screen.getAllByRole('row').slice(1);
    expect(renderedRows.length).toBeGreaterThan(0);
    expect(renderedRows.length).toBeLessThan(120);

    scroller.scrollTop = 2000;
    await userEvent.click(screen.getByRole('button', { name: 'Book' }));
    expect(scroller.scrollTop).toBe(0);

    scroller.scrollTop = 1500;
    rerender(
      <I18nProvider i18n={i18n}>
        <MemoryRouter>
          <BookList books={books} statuses={new Map()} search="Book 0" onDelete={vi.fn()} />
        </MemoryRouter>
      </I18nProvider>,
    );
    expect(screen.getByTestId('studio-books-scroller').scrollTop).toBe(0);
  });

  it('breaks ties on narrated score using done and total counts', async () => {
    const books = [
      makeBook({ id: 'b1', title: 'Half Small' }),
      makeBook({ id: 'b2', title: 'Half Large' }),
      makeBook({ id: 'b3', title: 'Empty A' }),
      makeBook({ id: 'b4', title: 'Empty B' }),
    ];
    const statuses = new Map<string, BookRowStatus>([
      ['b1', { narrated: { done: 1, total: 2 }, published: 'none' }],
      ['b2', { narrated: { done: 5, total: 10 }, published: 'none' }],
      ['b3', { narrated: { done: 0, total: 0 }, published: 'none' }],
      ['b4', { narrated: { done: 0, total: 3 }, published: 'none' }],
    ]);
    renderList(books, statuses);
    await userEvent.click(screen.getByRole('button', { name: 'Narrated' }));
    expect(rowTitles()).toEqual(['Empty A', 'Empty B', 'Half Small', 'Half Large']);
  });

  it('shows series badges, filters and orders by series, and groups by series', async () => {
    const onSelectSeries = vi.fn();
    const books = [
      makeBook({ id: 'b2', title: 'Beta', series: 'Saga', seriesIndex: 2 }),
      makeBook({ id: 'b1', title: 'Zeta', series: 'Saga', seriesIndex: 1 }),
      makeBook({ id: 'b3', title: 'Solo' }),
    ];
    const { rerender } = render(
      <I18nProvider i18n={i18n}>
        <MemoryRouter>
          <BookList books={books} statuses={new Map()} onSelectSeries={onSelectSeries} onDelete={vi.fn()} />
        </MemoryRouter>
      </I18nProvider>,
    );
    await userEvent.click(screen.getByRole('button', { name: 'Saga #1' }));
    expect(onSelectSeries).toHaveBeenCalledWith('Saga');

    // When filtered by series with default sort, order is by seriesIndex (#1 Zeta before #2 Beta).
    rerender(
      <I18nProvider i18n={i18n}>
        <MemoryRouter>
          <BookList books={books} statuses={new Map()} seriesFilter="Saga" onDelete={vi.fn()} />
        </MemoryRouter>
      </I18nProvider>,
    );
    expect(rowTitles()).toEqual(['Zeta', 'Beta']);

    // Grouped mode shows Series header and Standalone group last.
    rerender(
      <I18nProvider i18n={i18n}>
        <MemoryRouter>
          <BookList books={books} statuses={new Map()} groupBySeries onDelete={vi.fn()} />
        </MemoryRouter>
      </I18nProvider>,
    );
    expect(screen.getByText('Saga')).toBeTruthy();
    expect(screen.getByText('Standalone')).toBeTruthy();
    expect(screen.getAllByRole('link').map((a) => a.textContent)).toEqual(['Zeta', 'Beta', 'Solo']);
    expect((screen.getByRole('button', { name: 'Book' }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByRole('columnheader', { name: 'Book' }).getAttribute('aria-sort')).toBe('none');
  });

  it('restores seriesIndex ordering when Book sort returns to ascending after another sort', async () => {
    const books = [
      makeBook({ id: 'b2', title: 'Alpha', series: 'Saga', seriesIndex: 2 }),
      makeBook({ id: 'b1', title: 'Zeta', series: 'Saga', seriesIndex: 1 }),
    ];
    renderList(books, new Map(), { seriesFilter: 'Saga' });
    // Toggle Book sort descending then back to ascending (new array reference).
    const bookBtn = screen.getByRole('button', { name: 'Book' });
    await userEvent.click(bookBtn);
    await userEvent.click(bookBtn);
    expect(rowTitles()).toEqual(['Zeta', 'Alpha']);
  });
});

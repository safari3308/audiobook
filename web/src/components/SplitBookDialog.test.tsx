import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { BookDetail, BookSummary } from '../api/books';
import { activateLocale } from '../i18n';
import { renderWithProviders } from '../test/helpers';
import { SplitBookDialog } from './SplitBookDialog';

beforeEach(() => activateLocale('en'));

const makeDetail = (titles: string[] = ['Q.1 - Ch 1', 'Q.1 - Ch 2', 'Q.2 - Ch 1', 'Q.2 - Ch 2']): BookDetail => ({
  id: 'src',
  title: 'Omnibus',
  author: 'Author',
  language: 'en',
  sourceFormat: 'epub',
  sourceFileName: 'omni.epub',
  hasCover: true,
  voice: 'v1',
  speed: 1,
  series: '',
  seriesIndex: 0,
  chapterCount: titles.length + 1,
  createdAt: '',
  updatedAt: '',
  contributors: [],
  credits: '',
  undoSplit: false,
  chapters: [
    { id: 'intro', title: 'Introduction', kind: 'introduction', excluded: false, paragraphCount: 1, characterCount: 20 },
    ...titles.map((title, i) => ({
      id: `c${i + 1}`,
      title,
      excluded: i === 1, // c2 is Leave out
      paragraphCount: 5,
      characterCount: 100 * (i + 1),
    })),
  ],
});

describe('SplitBookDialog', () => {
  it('shows audio notice when source has audio and suggests parts from prefixes', async () => {
    const onSubmit = vi.fn(async (): Promise<BookSummary[]> => [
      { ...makeDetail(), id: 'new-1', title: 'Omnibus - Q.1', series: 'Omnibus', seriesIndex: 1, chapterCount: 2 },
      { ...makeDetail(), id: 'new-2', title: 'Omnibus - Q.2', series: 'Omnibus', seriesIndex: 2, chapterCount: 3 },
    ]);
    const onClose = vi.fn();
    renderWithProviders(<SplitBookDialog book={makeDetail()} hasAudio onSubmit={onSubmit} onClose={onClose} />);

    expect(screen.getByRole('note').textContent).toContain('Audio is not copied');
    // Default part skips intro and leave-out c2: 3 chapters (100 + 300 + 400 = 800 chars).
    expect(screen.getByText('3 chapters · 800 chars')).toBeTruthy();

    // Unchecking Skip Leave out chapters includes c2 (+200 chars).
    await userEvent.click(screen.getByRole('checkbox', { name: 'Skip Leave out chapters' }));
    expect(screen.getByText('4 chapters · 1,000 chars')).toBeTruthy();
    await userEvent.click(screen.getByRole('checkbox', { name: 'Skip Leave out chapters' }));

    // Prefix suggestion populates 2 editable parts.
    await userEvent.click(screen.getByRole('button', { name: 'Suggest from title prefixes' }));
    expect(screen.getByRole('status').textContent).toContain('Suggested 2 books');
    expect((screen.getByRole('textbox', { name: 'Part 1 title' }) as HTMLInputElement).value).toBe('Omnibus - Q.1');
    expect((screen.getByRole('textbox', { name: 'Part 2 title' }) as HTMLInputElement).value).toBe('Omnibus - Q.2');

    // Submit and verify created books links.
    await userEvent.click(screen.getByRole('button', { name: 'Split book' }));
    await waitFor(() => expect(onSubmit).toHaveBeenCalledTimes(1));
    expect(onSubmit).toHaveBeenCalledWith({
      parts: [
        { title: 'Omnibus - Q.1', startChapterId: 'c1', endChapterId: 'c2', series: 'Omnibus', seriesIndex: 1 },
        { title: 'Omnibus - Q.2', startChapterId: 'c3', endChapterId: 'c4', series: 'Omnibus', seriesIndex: 2 },
      ],
      skipLeaveOut: true,
      addIntroduction: true,
    });
    expect(await screen.findByText('Created 2 books')).toBeTruthy();
    expect(screen.getAllByRole('link', { name: 'Open book' }).map((a) => a.getAttribute('href'))).toEqual([
      '/books/new-1',
      '/books/new-2',
    ]);
  });

  it('adds, reorders, removes parts, and reports empty prefix suggestions and errors', async () => {
    const onSubmit = vi.fn().mockRejectedValue(new Error('disk full'));
    const onClose = vi.fn();
    renderWithProviders(
      <SplitBookDialog book={makeDetail(['Ch 1', 'Ch 2', 'Ch 3'])} hasAudio={false} onSubmit={onSubmit} onClose={onClose} />,
    );
    expect(screen.queryByRole('note')).toBeNull();

    await userEvent.click(screen.getByRole('button', { name: 'Suggest from title prefixes' }));
    expect(screen.getByRole('status').textContent).toContain('No repeated volume prefixes');

    await userEvent.click(screen.getByRole('button', { name: 'Add part' }));
    const title2 = screen.getByRole('textbox', { name: 'Part 2 title' });
    expect((title2 as HTMLInputElement).value).toBe('Omnibus - 2');

    await userEvent.click(screen.getByRole('button', { name: 'Move part 2 up' }));
    expect((screen.getByRole('textbox', { name: 'Part 1 title' }) as HTMLInputElement).value).toBe('Omnibus - 2');

    await userEvent.click(screen.getByRole('button', { name: 'Remove part 1' }));
    expect(screen.queryByTestId('split-part-1')).toBeNull();

    // Validation blocks blank title.
    const title1 = screen.getByRole('textbox', { name: 'Part 1 title' });
    await userEvent.clear(title1);
    expect(screen.getByRole('alert').textContent).toContain('Title is required.');
    expect((screen.getByRole('button', { name: 'Split book' }) as HTMLButtonElement).disabled).toBe(true);

    // Restoring title and failing submit shows server error.
    await userEvent.type(title1, 'Fixed');
    await userEvent.click(screen.getByRole('button', { name: 'Split book' }));
    expect((await screen.findByRole('alert')).textContent).toContain('disk full');

    await userEvent.keyboard('{Escape}');
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('uses singular plural forms for 1 book and 1 chapter', async () => {
    const single = makeDetail(['Only']);
    single.chapters = [
      { id: 'c1', title: 'Only', excluded: false, paragraphCount: 1, characterCount: 1 },
    ];
    const onSubmit = vi.fn(async (): Promise<BookSummary[]> => [
      { ...single, id: 'n1', title: 'Omnibus - 1', chapterCount: 1 },
    ]);
    renderWithProviders(<SplitBookDialog book={single} hasAudio={false} onSubmit={onSubmit} onClose={() => {}} />);

    expect(screen.getByText('1 chapter · 1 char')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Split book' }));
    expect(await screen.findByText('Created 1 book')).toBeTruthy();
    expect(screen.getByText('1 chapter')).toBeTruthy();
  });
});

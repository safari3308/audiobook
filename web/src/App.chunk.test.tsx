import { expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { activateLocale } from './i18n';
import { renderWithProviders, routeFetch } from './test/helpers';
import App from './App';

vi.mock('./pages/ChapterPage', () => {
  throw new Error('the chunk is gone');
});

it('keeps the Book page when the editor cannot be loaded', async () => {
  activateLocale('en');
  vi.spyOn(console, 'error').mockImplementation(() => {});
  routeFetch({
    '/api/info': { mode: 'studio' },
    '/api/studio/books/b1': { id: 'b1', title: 'Dế Mèn', author: '', language: 'vi', voice: '', speed: 1, hasCover: false, updatedAt: '', contributors: [], chapters: [{ id: 'c1', title: 'Chương 1', excluded: false, paragraphCount: 1, characterCount: 1 }] },
    '/api/studio/books/b1/narration': { job: null, chapters: [] },
  });
  renderWithProviders(<App />, '/books/b1/chapters/c1');
  expect(await screen.findByText('This part of the page could not be loaded.')).toBeTruthy();
  expect(screen.getByRole('link', { name: 'Chương 1' })).toBeTruthy();
});

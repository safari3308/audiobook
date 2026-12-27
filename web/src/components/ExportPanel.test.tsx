import { beforeEach, describe, expect, it } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { ExportPanel } from './ExportPanel';

beforeEach(() => activateLocale('en'));

describe('ExportPanel', () => {
  it('shows the count, warnings and a download link, and asks again when Leave out Chapters are asked for', async () => {
    const f = routeFetch({
      '/api/studio/books/b1/export/check': { includeExcluded: false, chapters: 2, warnings: [{ code: 'stale-audio', count: 1 }, { code: 'created-with-title' }] },
      '/api/studio/books/b1/export/check?includeExcluded=1': { includeExcluded: true, chapters: 3, warnings: [] },
    });
    renderWithProviders(<ExportPanel bookId="b1" refreshKey="1" />);
    expect(await screen.findByText('2 chapters will be exported.')).toBeTruthy();
    expect(screen.getByText(/1 chapters have audio older than their text/)).toBeTruthy();
    expect(screen.getByText(/Created with/)).toBeTruthy();
    const link = screen.getByRole('link', { name: 'Download EPUB' }) as HTMLAnchorElement;
    expect(link.getAttribute('href')).toBe('/api/studio/books/b1/export.epub');
    expect(link.hasAttribute('download')).toBe(true);

    await userEvent.click(screen.getByRole('checkbox', { name: /Also export chapters set to Leave out/ }));
    expect(await screen.findByText('3 chapters will be exported.')).toBeTruthy();
    expect(screen.queryByText(/Created with/)).toBeNull();
    expect((screen.getByRole('link', { name: 'Download EPUB' }) as HTMLAnchorElement).getAttribute('href')).toBe('/api/studio/books/b1/export.epub?includeExcluded=1');
    expect(f.mock.calls.length).toBeGreaterThanOrEqual(2);
  });

  it('offers no download when nothing would be exported', async () => {
    routeFetch({ '/api/studio/books/b1/export/check': { includeExcluded: false, chapters: 0, warnings: [] } });
    renderWithProviders(<ExportPanel bookId="b1" refreshKey="1" />);
    expect(await screen.findByText('0 chapters will be exported.')).toBeTruthy();
    expect(screen.queryByRole('link', { name: 'Download EPUB' })).toBeNull();
    expect(screen.getByText('Download EPUB').getAttribute('aria-disabled')).toBe('true');
  });

  it('shows a failed check', async () => {
    routeFetch({ '/api/studio/books/b1/export/check': 500 });
    renderWithProviders(<ExportPanel bookId="b1" refreshKey="1" />);
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('500'));
    expect(screen.queryByRole('link', { name: 'Download EPUB' })).toBeNull();
  });
});

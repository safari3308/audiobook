import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { renderWithProviders, routeFetch } from '../test/helpers';
import type { AdminBook, AdminStorage } from '../api/admin';
import { AdminPage } from './AdminPage';

beforeEach(() => activateLocale('en'));
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const studios = { '/api/admin/studios': { studios: [], code: { id: '', state: 'none', secondsLeft: 0 }, sharedToken: false } };
const storage = (over: Partial<AdminStorage> = {}): AdminStorage => ({
  name: 'main', label: 'cloud', main: true, reachable: true, configured: true, counted: true, usedBytes: 1_500_000_000, limitBytes: 0, freeingBytes: 0, retiringBytes: 0, ...over,
});
const nas = (over: Partial<AdminStorage> = {}) => storage({ name: 'nas', label: 'nas', main: false, limitBytes: 20_000_000_000, ...over });
const book = (over: Partial<AdminBook> = {}): AdminBook => ({
  id: 'aaaaaaaaaaaa', title: 'A long walk', publishedAt: '2026-12-01T10:00:00Z', audioBytes: 421_000_000, audioStorage: 'nas', configured: true,
  frees: [{ storage: 'cloud', bytes: 4_600_000 }, { storage: 'nas', bytes: 421_000_000 }], ...over,
});
const answers = (storages: AdminStorage[], books: AdminBook[]) => ({ ...studios, '/api/admin/storages': { storages }, '/api/admin/books': { books } });
const show = () => renderWithProviders(<AdminPage />);
const button = () => screen.findByRole('button', { name: 'Delete A long walk' });

describe('Storages and books on the Admin page', () => {
  it('shows each Storage with what it holds and what is to be freed', async () => {
    routeFetch(
      answers(
        [
          storage({ freeingBytes: 2_000_000 }),
          nas(),
          nas({ name: 'off', label: 'off', reachable: false, freeingBytes: 5_000_000 }),
          nas({ name: 'gone', label: 'gone', reachable: false, configured: false, freeingBytes: 7_000_000 }),
          nas({ name: 'slow', label: 'slow', usedBytes: null }),
          nas({ name: 'disk', label: 'disk', counted: false, usedBytes: 0 }),
        ],
        [book({ audioStorage: 'gone', configured: false })],
      ),
    );
    show();
    expect(await screen.findByText('1.5 GB used, no limit')).toBeTruthy();
    expect(screen.getByText('1.5 GB of 20 GB used')).toBeTruthy();
    expect(screen.getByText('2.0 MB of deleted books is being freed.')).toBeTruthy();
    expect(screen.getByText('5.0 MB of deleted books will be freed when this storage can be used again.')).toBeTruthy();
    expect(screen.getByText('7.0 MB of deleted books will be freed when this storage is configured again.')).toBeTruthy();
    expect(screen.getByText('Not configured.')).toBeTruthy();
    expect(screen.getByText('Used space is not known yet.')).toBeTruthy();
    expect(screen.getByText('Audio: 421 MB in gone')).toBeTruthy();
    expect(screen.getByText('This storage is not configured. The audio cannot be played.')).toBeTruthy();
  });

  it('asks before a delete, then drops the book and moves the focus', async () => {
    let books = [book()];
    const fetch = routeFetch({
      ...studios,
      '/api/admin/storages': { storages: [storage(), nas()] },
      '/api/admin/books': () => ({ books }),
      'DELETE /api/admin/books/aaaaaaaaaaaa': () => {
        books = [];
        return 204;
      },
    });
    show();
    await userEvent.click(await button());
    const dialog = within(screen.getByRole('alertdialog'));
    expect(dialog.getByText('Listeners cannot open "A long walk" any more. Their Progress and Bookmarks are kept. The Book in Studio is not touched and can be published again. This frees 4.6 MB in cloud and 421 MB in nas.')).toBeTruthy();
    expect(document.activeElement).toBe(dialog.getByRole('button', { name: 'Cancel' }));
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(fetch).not.toHaveBeenCalledWith('/api/admin/books/aaaaaaaaaaaa', { method: 'DELETE' });
    expect(document.activeElement).toBe(await button());

    await userEvent.keyboard('{Enter}');
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Delete' }));
    expect(await screen.findByText('No book is published.')).toBeTruthy();
    expect(document.activeElement).toBe(screen.getByRole('heading', { name: 'Published books' }));
    expect(screen.queryByText(/unpublish/i)).toBeNull();
  });

  const confirm = async () => {
    await userEvent.click(await button());
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Delete' }));
  };

  it('says when a delete did not work and keeps the book', async () => {
    routeFetch({ ...answers([storage()], [book()]), 'DELETE /api/admin/books/aaaaaaaaaaaa': 500 });
    show();
    await confirm();
    expect(await screen.findByText('Could not delete the book. Try again.')).toBeTruthy();
    expect(await button()).toBeTruthy();
  });

  it('takes a book someone else removed as done', async () => {
    let books = [book()];
    routeFetch({
      ...answers([storage()], []),
      '/api/admin/books': () => ({ books }),
      'DELETE /api/admin/books/aaaaaaaaaaaa': () => {
        books = [];
        return 404;
      },
    });
    show();
    await confirm();
    expect(await screen.findByText('No book is published.')).toBeTruthy();
    expect(screen.queryByText('Could not delete the book. Try again.')).toBeNull();
  });

  const later = (ms = 15_000) => act(() => vi.advanceTimersByTimeAsync(ms));
  const asked = (fetch: ReturnType<typeof routeFetch>, path: string) => fetch.mock.calls.filter(([url]) => url === path).length;

  /** A page with 2 MB still to be freed; `left` changes what Hosting answers to a poll. */
  function freeingPage() {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const hosting = { left: 2_000_000, fails: false };
    const fetch = routeFetch({
      ...answers([], []),
      '/api/admin/storages': () => ({ storages: [storage({ freeingBytes: hosting.left })] }),
      '/api/admin/storages/freeing': () => (hosting.fails ? 500 : { freeing: hosting.left ? { main: hosting.left } : {} }),
    });
    show();
    return { hosting, fetch };
  }

  it('polls without listing the storages, and lists them once when freeing ends', async () => {
    const { hosting, fetch } = freeingPage();
    expect(await screen.findByText('2.0 MB of deleted books is being freed.')).toBeTruthy();
    await later(14_000);
    expect(asked(fetch, '/api/admin/storages/freeing')).toBe(0);
    hosting.left = 1_000_000;
    await later(1_000);
    expect(await screen.findByText('1.0 MB of deleted books is being freed.')).toBeTruthy();
    await later();
    expect(asked(fetch, '/api/admin/storages/freeing')).toBe(2);
    expect(asked(fetch, '/api/admin/storages')).toBe(1);
    hosting.left = 0;
    await later();
    await waitFor(() => expect(screen.queryByText(/of deleted books is being freed/)).toBeNull());
    expect(asked(fetch, '/api/admin/storages')).toBe(2);
    const calls = fetch.mock.calls.length;
    await later(60_000);
    expect(fetch.mock.calls.length).toBe(calls);
  });

  it('goes on polling after a poll that failed, and clears the error', async () => {
    const { hosting } = freeingPage();
    await screen.findByText(/of deleted books is being freed/);
    hosting.fails = true;
    await later();
    expect(await screen.findByText('Could not reach the server.')).toBeTruthy();
    hosting.fails = false;
    hosting.left = 1_000_000;
    await later();
    expect(await screen.findByText('1.0 MB of deleted books is being freed.')).toBeTruthy();
    expect(screen.queryByText('Could not reach the server.')).toBeNull();
  });

  it('does not poll while the page is hidden', async () => {
    const { fetch } = freeingPage();
    await screen.findByText(/of deleted books is being freed/);
    const state = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    act(() => void document.dispatchEvent(new Event('visibilitychange')));
    await later(60_000);
    expect(asked(fetch, '/api/admin/storages/freeing')).toBe(0);
    state.mockReturnValue('visible');
    act(() => void document.dispatchEvent(new Event('visibilitychange')));
    await later();
    expect(asked(fetch, '/api/admin/storages/freeing')).toBe(1);
    state.mockRestore();
  });

  it('announces the start and the end of freeing, not each size', async () => {
    const { hosting } = freeingPage();
    const line = await screen.findByText('2.0 MB of deleted books is being freed.');
    expect(line.getAttribute('role')).toBeNull();
    const said = () => screen.getAllByRole('status').map((e) => e.textContent).join('');
    expect(said()).toBe('Freeing the space of deleted books in cloud.');
    hosting.left = 1_000_000;
    await later();
    await screen.findByText('1.0 MB of deleted books is being freed.');
    expect(said()).toBe('Freeing the space of deleted books in cloud.');
    hosting.left = 0;
    await later();
    await waitFor(() => expect(said()).toBe('The space of deleted books in cloud has been freed.'));
  });

  it('offers to try again when the first load failed', async () => {
    let up = false;
    routeFetch({
      ...studios,
      '/api/admin/storages': () => (up ? { storages: [storage()] } : 500),
      '/api/admin/books': () => (up ? { books: [] } : 500),
    });
    show();
    expect(await screen.findByText('Could not reach the server.')).toBeTruthy();
    expect(screen.queryByText('Loading…')).toBeNull();
    up = true;
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('No book is published.')).toBeTruthy();
    expect(screen.queryByText('Could not reach the server.')).toBeNull();
  });

  it('is in Vietnamese too', async () => {
    await activateLocale('vi');
    routeFetch(answers([storage()], [book()]));
    show();
    await userEvent.click(await screen.findByRole('button', { name: /A long walk/ }));
    const question = screen.getByRole('alertdialog').textContent;
    expect(question).toContain('4.6 MB ở cloud và 421 MB ở nas');
    expect(question).not.toContain('Gỡ xuất bản');
  });
});

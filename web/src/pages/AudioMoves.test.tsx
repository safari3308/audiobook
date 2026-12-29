import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { renderWithProviders, routeFetch } from '../test/helpers';
import type { AdminBook, AdminStorage, AudioMove } from '../api/admin';
import { AdminPage } from './AdminPage';

beforeEach(() => activateLocale('en'));
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const storage = (over: Partial<AdminStorage> = {}): AdminStorage => ({
  name: 'main', label: 'Cloud', main: true, reachable: true, configured: true, counted: true, usedBytes: 1_000, limitBytes: 0, freeingBytes: 0, retiringBytes: 0, ...over,
});
const nas = (over: Partial<AdminStorage> = {}) => storage({ name: 'nas', label: 'nas', main: false, ...over });
const book = (id: string, title: string, over: Partial<AdminBook> = {}): AdminBook => ({
  id, title, publishedAt: '2026-12-01T10:00:00Z', audioBytes: 2_000_000, audioStorage: 'Cloud', configured: true, frees: [], ...over,
});
const A = book('aaaaaaaaaaaa', 'A long walk');
const B = book('bbbbbbbbbbbb', 'Short tales');
const move = (over: Partial<AudioMove> = {}): AudioMove => ({
  id: 1, book: A.id, title: A.title, from: 'main', to: 'nas', state: 'copying', filesDone: 1, filesTotal: 4, bytesDone: 500_000, bytesTotal: 2_000_000, ...over,
});

function page(start: { storages?: AdminStorage[]; books?: AdminBook[]; moves?: AudioMove[] } = {}, routes: Record<string, unknown> = {}) {
  const hosting = { moves: start.moves ?? [], storages: start.storages ?? [storage(), nas()], books: start.books ?? [A, B], down: false };
  const fetch = routeFetch({
    '/api/admin/studios': { studios: [], code: { id: '', state: 'none', secondsLeft: 0 }, sharedToken: false },
    '/api/admin/storages': () => ({ storages: hosting.storages }),
    '/api/admin/books': () => ({ books: hosting.books }),
    '/api/admin/audio-moves': () => (hosting.down ? 500 : { moves: hosting.moves }),
    ...routes,
  });
  renderWithProviders(<AdminPage />);
  return { hosting, fetch };
}

const asked = (fetch: ReturnType<typeof routeFetch>, path: string) => fetch.mock.calls.filter(([url, init]) => url === path && (init?.method ?? 'GET') === 'GET').length;
const later = (ms = 3_000) => act(() => vi.advanceTimersByTimeAsync(ms));
const moveButton = () => screen.findByRole('button', { name: /^Move( the)? audio/ });

describe('Move Audio on the Admin page', () => {
  it('shows nothing new with one Storage', async () => {
    const { fetch } = page({ storages: [storage(), nas({ configured: false, reachable: false })] });
    await screen.findByText('A long walk');
    await screen.findByText('Not configured.');
    expect(screen.queryByRole('checkbox')).toBeNull();
    expect(screen.queryByRole('combobox')).toBeNull();
    expect(screen.queryByText('Audio moves')).toBeNull();
    expect(asked(fetch, '/api/admin/audio-moves')).toBe(0);
  });

  it('moves the chosen books by keyboard, after saying what it means', async () => {
    const sent: unknown[] = [];
    const { hosting } = page(
      {},
      {
        'POST /api/admin/audio-moves': (init: RequestInit) => {
          sent.push(JSON.parse(String(init.body)));
          hosting.moves = [move({ state: 'queued' })];
          return { refused: [{ book: B.id, error: 'this book is being published', code: 'being_published' }] };
        },
      },
    );
    const first = await screen.findByRole('checkbox', { name: 'A long walk' });
    expect((await moveButton()).hasAttribute('disabled')).toBe(true);
    first.focus();
    await userEvent.keyboard(' ');
    await userEvent.click(screen.getByRole('checkbox', { name: 'Short tales' }));
    await userEvent.click(screen.getByRole('checkbox', { name: 'Short tales' }));
    await userEvent.click(screen.getByRole('checkbox', { name: 'Short tales' }));
    expect((screen.getByRole('combobox', { name: 'Move audio to' }) as HTMLSelectElement).value).toBe('nas');
    (await moveButton()).focus();
    await userEvent.keyboard('{Enter}');
    const dialog = screen.getByRole('alertdialog');
    expect(dialog.textContent).toContain('The audio of 2 books (4.0 MB) moves to nas.');
    expect(dialog.textContent).toContain('Listeners go on listening. The old audio is deleted 24 hours after a book has moved. A slow storage can take hours.');
    await userEvent.keyboard('{Escape}');
    expect(sent).toEqual([]);
    await userEvent.keyboard('{Enter}');
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Move' }));
    expect(await screen.findByText('Short tales: This book is being published. Try again when that is done.', { exact: false })).toBeTruthy();
    expect(sent).toEqual([{ books: [A.id, B.id], to: 'nas' }]);
    expect(screen.getByText('From Cloud to nas')).toBeTruthy();
    expect(screen.getByText('Waiting for its turn.')).toBeTruthy();
    expect(document.activeElement).toBe(screen.getByRole('heading', { name: 'Audio moves' }));
    // A queued Book can be neither chosen nor deleted.
    expect((screen.getByRole('checkbox', { name: 'A long walk' }) as HTMLInputElement).disabled).toBe(true);
    expect(screen.getByRole('button', { name: 'Delete A long walk' }).hasAttribute('disabled')).toBe(true);
    expect(screen.getByText('Its audio is being moved.')).toBeTruthy();
  });

  it('shows the progress, polls while a move runs and lists books again once it ends', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const { hosting, fetch } = page({ moves: [move()] });
    expect(await screen.findByText('1 of 4 files, 500 KB of 2.0 MB')).toBeTruthy();
    const bar = screen.getByRole('progressbar', { name: 'Progress of A long walk' }) as HTMLProgressElement;
    expect([bar.value, bar.max]).toEqual([500_000, 2_000_000]);
    const said = () => screen.getAllByRole('status').map((e) => e.textContent).join('');
    expect(said()).toBe('Copying.');
    hosting.moves = [move({ filesDone: 2 })];
    await later();
    expect(await screen.findByText('2 of 4 files, 500 KB of 2.0 MB')).toBeTruthy();
    expect(said()).toBe('Copying.');
    expect(asked(fetch, '/api/admin/storages')).toBe(1);

    hosting.down = true;
    await later();
    expect(await screen.findByText('Could not reach the server.')).toBeTruthy();
    hosting.down = false;
    const hidden = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    act(() => void document.dispatchEvent(new Event('visibilitychange')));
    const before = asked(fetch, '/api/admin/audio-moves');
    await later(60_000);
    expect(asked(fetch, '/api/admin/audio-moves')).toBe(before);
    hidden.mockReturnValue('visible');
    act(() => void document.dispatchEvent(new Event('visibilitychange')));
    hidden.mockRestore();

    hosting.moves = [move({ state: 'done', filesDone: 4 })];
    hosting.storages = [storage({ retiringBytes: 2_000_000, retiringUntil: '2026-12-30T10:00:00Z' }), nas()];
    await later();
    expect(await screen.findByText('Moved.')).toBeTruthy();
    expect(await screen.findByText(/2\.0 MB of old audio of moved books will be deleted\. The last of it is due on Dec 30, 2026/)).toBeTruthy();
    expect(screen.queryByText('Could not reach the server.')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Cancel the move of A long walk' })).toBeNull();
    const calls = fetch.mock.calls.length;
    await later(60_000);
    expect(fetch.mock.calls.length).toBe(calls);
  });

  it('says that a move waits to try again', async () => {
    page({ moves: [move({ errorCode: 'storage_unavailable', errorStorage: 'nas' })] });
    expect(await screen.findByText('Waiting to try again.')).toBeTruthy();
    expect(screen.getByText('nas cannot be used right now.')).toBeTruthy();
  });

  it('says why a move stopped, and continues it', async () => {
    const stopped = move({ state: 'stopped', errorCode: 'storage_full', errorStorage: 'nas', error: 'storage "nas" is full: 1 GB needed' });
    const { hosting } = page(
      { moves: [stopped] },
      {
        'POST /api/admin/audio-moves/1/continue': () => {
          hosting.moves = [move({ state: 'queued' })];
          return 204;
        },
      },
    );
    expect(await screen.findByText(/Not enough free space in nas\./)).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Continue the move of A long walk' }));
    expect(await screen.findByText('Waiting for its turn.')).toBeTruthy();
  });

  it('shows that a cancel is under way until Hosting answers', async () => {
    let answer = (_: number) => {};
    const { hosting } = page({ moves: [move()] }, { 'DELETE /api/admin/audio-moves/1': () => new Promise<number>((done) => (answer = done)) });
    await userEvent.click(await screen.findByRole('button', { name: 'Cancel the move of A long walk' }));
    expect(screen.getByText('Cancelling…')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Cancel the move of A long walk' }).hasAttribute('disabled')).toBe(true);
    hosting.moves = [move({ state: 'cancelled' })];
    await act(async () => answer(204));
    expect(await screen.findByText('Cancelled. The book stays where it was.')).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  const refusal = (status: number, body: object) => () => new Response(JSON.stringify(body), { status });

  it('takes a move that moved on by itself, and says any other failure', async () => {
    const { hosting } = page(
      { moves: [move(), move({ id: 2, book: B.id, title: B.title, state: 'stopped' })] },
      {
        'DELETE /api/admin/audio-moves/1': refusal(409, { error: 'the move is not in a state for that', code: 'move_state' }),
        'POST /api/admin/audio-moves/2/continue': refusal(503, { error: 'storage "nas" is not configured', code: 'storage_unconfigured', storage: 'nas' }),
        'DELETE /api/admin/audio-moves/2': () => new Response('nope', { status: 502 }),
      },
    );
    await userEvent.click(await screen.findByRole('button', { name: 'Cancel the move of A long walk' }));
    expect(screen.queryByRole('alert')).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: 'Continue the move of Short tales' }));
    expect(await screen.findByText('nas is not configured.')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Cancel the move of Short tales' }));
    expect(await screen.findByText('That did not work. Try again.')).toBeTruthy();
    expect(hosting.moves).toHaveLength(2);
  });

  it('says when a move could not be asked for, and when a delete is refused for a move', async () => {
    page({}, { 'POST /api/admin/audio-moves': 500, 'DELETE /api/admin/books/aaaaaaaaaaaa': refusal(409, { error: 'x', code: 'audio_moving' }) });
    await userEvent.click(await screen.findByRole('checkbox', { name: 'A long walk' }));
    await userEvent.click(await moveButton());
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Move' }));
    expect(await screen.findByText('That did not work. Try again.')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Delete A long walk' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Delete' }));
    expect(await screen.findByText('The audio of this book is being moved. Cancel the move, or wait until it is done, then delete.')).toBeTruthy();
  });

  it.each([
    ['storage_foreign', /^nas holds another library/],
    ['storage_unavailable', /^nas cannot be used right now\.$/],
    ['storage_deleting', /^nas is still deleting files/],
    ['file_lost', /^nas has lost a file of this book\. Publish the book again from Studio, then press Continue\. plain words$/],
    ['file_damaged', /^A file of this book in nas is damaged\. Publishing again does not replace it: delete the book here, publish it again from Studio, then move it again\. plain words$/],
    ['copy_not_kept', /^nas did not keep a file as it was sent\. plain words$/],
    ['already_there', /^The audio is in that storage already\.$/],
    ['audio_moving', /^Its audio is being moved\.$/],
    ['not_published', /^This book is not published any more\.$/],
    [undefined, /^plain words$/],
  ])('gives the reason %s', async (errorCode, text) => {
    page({ moves: [move({ state: 'stopped', errorCode, errorStorage: 'nas', error: errorCode === 'storage_foreign' ? '' : 'plain words' })] });
    await waitFor(() => expect(screen.getAllByText(text, { exact: true, normalizer: (s) => s.trim() }).length).toBeGreaterThan(0));
  });

  it('gives no date for old audio in a Storage that is not configured', async () => {
    page({ storages: [storage(), nas({ configured: false, reachable: false, retiringBytes: 2_000_000, retiringUntil: '2026-12-30T10:00:00Z' })] });
    expect(await screen.findByText('2.0 MB of old audio of moved books stays there until this storage is configured again.')).toBeTruthy();
    expect(screen.queryByText(/will be deleted/)).toBeNull();
  });

  it('names a Storage that is off, and is in Vietnamese', async () => {
    await activateLocale('vi');
    page({ storages: [storage(), nas({ reachable: false })], moves: [move({ state: 'stopped', errorCode: 'storage_unavailable', errorStorage: 'nas' })] });
    expect(await screen.findByRole('option', { name: 'nas (hiện không kết nối được)' })).toBeTruthy();
    expect(await screen.findByText('Hiện không dùng được nas.')).toBeTruthy();
  });
});

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { renderAdmin } from '../test/admin';
import { routeFetch } from '../test/helpers';
import type { AdminBook, AdminStorage, AudioMove } from '../api/admin';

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

function setup(
  route: string,
  start: { storages?: AdminStorage[]; books?: AdminBook[]; moves?: AudioMove[] } = {},
  routes: Record<string, unknown> = {},
) {
  const hosting = { moves: start.moves ?? [], storages: start.storages ?? [storage(), nas()], books: start.books ?? [A, B], down: false };
  const fetch = routeFetch({
    '/api/admin/studios': { studios: [], code: { id: '', state: 'none', secondsLeft: 0 }, sharedToken: false },
    '/api/admin/storages': () => ({ storages: hosting.storages }),
    '/api/admin/books': () => ({ books: hosting.books }),
    '/api/admin/audio-moves': () => (hosting.down ? 500 : { moves: hosting.moves }),
    ...routes,
  });
  renderAdmin(route);
  return { hosting, fetch };
}

const asked = (fetch: ReturnType<typeof routeFetch>, path: string) =>
  fetch.mock.calls.filter(([url, init]) => url === path && (init?.method ?? 'GET') === 'GET').length;
const later = (ms = 3_000) => act(() => vi.advanceTimersByTimeAsync(ms));

describe('Move Audio on /admin/books and /admin/moves', () => {
  it('shows no move controls on /admin/books and shows empty state on /admin/moves with one Storage', async () => {
    const { fetch } = setup('/admin/books', { storages: [storage(), nas({ configured: false, reachable: false })] });
    await screen.findByText('A long walk');
    expect(screen.queryByRole('checkbox')).toBeNull();
    expect(screen.queryByRole('button', { name: /^Move / })).toBeNull();
    expect(asked(fetch, '/api/admin/audio-moves')).toBe(0);

    await userEvent.click(within(screen.getAllByRole('navigation', { name: 'Admin sections' })[0]).getByRole('link', { name: /Moves/ }));
    expect(await screen.findByText('Audio Moves need at least two configured Storages.')).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Go to Storages' }).getAttribute('href')).toBe('/admin/storages');
  });

  it('hides move controls when > 1 configured Storages exist but none accept audio', async () => {
    setup('/admin/books', {
      storages: [storage({ takesAudio: false }), nas({ takesAudio: false })],
    });
    await screen.findByText('A long walk');
    expect(screen.queryByRole('checkbox')).toBeNull();
    expect(screen.queryByRole('button', { name: /^Move / })).toBeNull();
  });

  it('disables row Move buttons while a move request is starting', async () => {
    let resolveMove: () => void = () => {};
    setup(
      '/admin/books',
      {},
      {
        'POST /api/admin/audio-moves': () =>
          new Promise<object>((done) => {
            resolveMove = () => done({ refused: [{ book: A.id, error: 'busy', code: 'being_published' }] });
          }),
      },
    );
    await userEvent.click(await screen.findByRole('button', { name: 'Move A long walk' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Move' }));
    await waitFor(() => expect((screen.getByRole('button', { name: 'Move A long walk' }) as HTMLButtonElement).disabled).toBe(true));
    expect((screen.getByRole('button', { name: 'Move Short tales' }) as HTMLButtonElement).disabled).toBe(true);
    await act(async () => resolveMove());
    await waitFor(() => expect((screen.getByRole('button', { name: 'Move Short tales' }) as HTMLButtonElement).disabled).toBe(false));
  });

  it('moves chosen books via sticky bulk bar, keeps refusal alert on /admin/books, and navigates when empty refused', async () => {
    const sent: unknown[] = [];
    let refuse = true;
    const { hosting } = setup(
      '/admin/books',
      {},
      {
        'POST /api/admin/audio-moves': (init: RequestInit) => {
          sent.push(JSON.parse(String(init.body)));
          if (refuse) {
            hosting.moves = [move({ state: 'queued' })];
            return { refused: [{ book: B.id, error: 'this book is being published', code: 'being_published' }] };
          }
          hosting.moves = [move({ state: 'queued' }), move({ id: 2, book: B.id, title: B.title, state: 'queued' })];
          return { refused: [] };
        },
      },
    );

    const first = await screen.findByRole('checkbox', { name: 'A long walk' });
    expect(screen.queryByRole('region', { name: 'Bulk actions' })).toBeNull();
    first.focus();
    await userEvent.keyboard(' ');
    await userEvent.click(screen.getByRole('checkbox', { name: 'Short tales' }));
    const bar = within(screen.getByRole('region', { name: 'Bulk actions' }));
    expect(bar.getByText('2 selected')).toBeTruthy();
    expect((bar.getByRole('combobox', { name: 'Move audio to' }) as HTMLSelectElement).value).toBe('nas');

    await userEvent.click(bar.getByRole('button', { name: 'Move audio' }));
    const dialog = screen.getByRole('alertdialog');
    expect(dialog.textContent).toContain('The audio of 2 books (4.0 MB) moves to nas.');
    expect(dialog.textContent).toContain('Listeners go on listening. The old audio is deleted 24 hours after a book has moved. A slow storage can take hours.');
    await userEvent.keyboard('{Escape}');
    expect(sent).toEqual([]);

    await userEvent.click(bar.getByRole('button', { name: 'Move audio' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Move' }));
    expect(await screen.findByText('Short tales: This book is being published. Try again when that is done.', { exact: false })).toBeTruthy();
    // Stays on /admin/books when refused is non-empty.
    expect(screen.getByRole('heading', { name: 'Books', level: 2 })).toBeTruthy();
    expect(sent).toEqual([{ books: [A.id, B.id], to: 'nas' }]);
    // Queued book cannot be selected or deleted.
    expect((screen.getByRole('checkbox', { name: 'A long walk' }) as HTMLInputElement).disabled).toBe(true);
    expect(screen.getByRole('button', { name: 'Delete A long walk' }).hasAttribute('disabled')).toBe(true);
    expect(screen.getByText('Its audio is being moved.')).toBeTruthy();

    // When refused is empty, navigates to /admin/moves.
    refuse = false;
    await userEvent.click(screen.getByRole('checkbox', { name: 'Short tales' }));
    await userEvent.click(within(screen.getByRole('region', { name: 'Bulk actions' })).getByRole('button', { name: 'Move audio' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Move' }));
    expect(await screen.findByRole('heading', { name: 'Active moves' })).toBeTruthy();
  });

  it('separates Active moves from Stopped & History, polls, and updates when done', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const { hosting, fetch } = setup('/admin/moves', {
      moves: [move(), move({ id: 2, book: B.id, title: B.title, state: 'stopped', errorCode: 'storage_full', errorStorage: 'nas' })],
    });
    const activeHeading = await screen.findByRole('heading', { name: 'Active moves' });
    const activeSection = within(activeHeading.closest('section')!);
    const historySection = within(screen.getByRole('heading', { name: 'Stopped & History' }).closest('section')!);
    expect(activeSection.getByText('A long walk')).toBeTruthy();
    expect(activeSection.getByText('1 of 4 files, 500 KB of 2.0 MB')).toBeTruthy();
    expect(historySection.getByText('Short tales')).toBeTruthy();

    const bar = activeSection.getByRole('progressbar', { name: 'Progress of A long walk' }) as HTMLProgressElement;
    expect([bar.value, bar.max]).toEqual([500_000, 2_000_000]);
    expect(activeSection.getByRole('status').textContent).toBe('Copying.');

    hosting.moves = [move({ filesDone: 2 }), hosting.moves[1]];
    await later();
    expect(await activeSection.findByText('2 of 4 files, 500 KB of 2.0 MB')).toBeTruthy();
    expect(activeSection.getByRole('status').textContent).toBe('Copying.');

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
    await later();
    expect(await screen.findByText('Moved.')).toBeTruthy();
    expect(screen.getByText('No active moves.')).toBeTruthy();
    expect(screen.queryByText('Could not reach the server.')).toBeNull();
    const calls = fetch.mock.calls.length;
    await later(60_000);
    expect(fetch.mock.calls.length).toBe(calls);
  });

  it('says that a move waits to try again and continues stopped moves', async () => {
    const { hosting } = setup(
      '/admin/moves',
      {
        moves: [
          move({ errorCode: 'storage_unavailable', errorStorage: 'nas' }),
          move({ id: 2, book: B.id, title: B.title, state: 'stopped', errorCode: 'storage_full', errorStorage: 'nas', error: 'storage "nas" is full: 1 GB needed' }),
        ],
      },
      {
        'POST /api/admin/audio-moves/2/continue': () => {
          hosting.moves = [hosting.moves[0], move({ id: 2, book: B.id, title: B.title, state: 'queued' })];
          return 204;
        },
      },
    );
    expect(await screen.findByText('Waiting to try again.')).toBeTruthy();
    expect(screen.getByText('nas cannot be used right now.')).toBeTruthy();
    expect(screen.getByText(/Not enough free space in nas\./)).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Continue the move of Short tales' }));
    expect(await screen.findByText('Waiting for its turn.')).toBeTruthy();
  });

  it('shows that a cancel is under way until Hosting answers', async () => {
    let answer = (_: number) => {};
    const { hosting } = setup('/admin/moves', { moves: [move()] }, { 'DELETE /api/admin/audio-moves/1': () => new Promise<number>((done) => (answer = done)) });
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
    const { hosting } = setup(
      '/admin/moves',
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
    setup('/admin/books', {}, { 'POST /api/admin/audio-moves': 500, 'DELETE /api/admin/books/aaaaaaaaaaaa': refusal(409, { error: 'x', code: 'audio_moving' }) });
    await userEvent.click(await screen.findByRole('checkbox', { name: 'A long walk' }));
    await userEvent.click(within(screen.getByRole('region', { name: 'Bulk actions' })).getByRole('button', { name: 'Move audio' }));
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
    setup('/admin/moves', { moves: [move({ state: 'stopped', errorCode, errorStorage: 'nas', error: errorCode === 'storage_foreign' ? '' : 'plain words' })] });
    await waitFor(() => expect(screen.getAllByText(text, { exact: true, normalizer: (s) => s.trim() }).length).toBeGreaterThan(0));
  });

  it('gives no date for old audio in a Storage that is not configured', async () => {
    setup('/admin/storages', { storages: [storage(), nas({ configured: false, reachable: false, retiringBytes: 2_000_000, retiringUntil: '2026-12-30T10:00:00Z' })] });
    expect(await screen.findByText('2.0 MB of old audio of moved books stays there until this storage is configured again.')).toBeTruthy();
    expect(screen.queryByText(/will be deleted/)).toBeNull();
  });

  it('names a Storage that is off, and is in Vietnamese', async () => {
    await activateLocale('vi');
    setup('/admin/books', { storages: [storage(), nas({ reachable: false })], moves: [move({ state: 'stopped', errorCode: 'storage_unavailable', errorStorage: 'nas' })] });
    await userEvent.click(await screen.findByRole('button', { name: 'Di chuyển A long walk' }));
    expect(await screen.findByRole('option', { name: 'nas (hiện không kết nối được)' })).toBeTruthy();
  });
});

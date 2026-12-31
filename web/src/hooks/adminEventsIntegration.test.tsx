import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook, screen, waitFor } from '@testing-library/react';
import type { AdminBook, AdminStorage, AudioMove } from '../api/admin';
import { activateLocale } from '../i18n';
import { resetAdminEvents } from '../lib/adminEvents';
import { renderAdmin } from '../test/admin';
import { FakeEventSource } from '../test/fakeEventSource';
import { routeFetch } from '../test/helpers';
import { useAdminLibrary } from './useAdminLibrary';
import { useAudioMoves } from './useAudioMoves';
import { useStudios } from './useStudios';

function setVisibility(state: DocumentVisibilityState) {
  Object.defineProperty(document, 'visibilityState', {
    configurable: true,
    value: state,
  });
  document.dispatchEvent(new Event('visibilitychange'));
}

const storage = (over: Partial<AdminStorage> = {}): AdminStorage => ({
  name: 'main',
  label: 'Cloud',
  kind: 's3',
  main: true,
  state: 'ready',
  reachable: true,
  configured: true,
  counted: true,
  usedBytes: 1_000_000,
  limitBytes: 10_000_000,
  freeingBytes: 0,
  retiringBytes: 0,
  ...over,
});

const book: AdminBook = {
  id: 'b1',
  title: 'Dune',
  publishedAt: '2026-12-01T10:00:00Z',
  audioBytes: 2_000_000,
  audioStorage: 'Cloud',
  configured: true,
  frees: [],
};

const move = (over: Partial<AudioMove> = {}): AudioMove => ({
  id: 1,
  book: 'b1',
  title: 'Dune',
  from: 'main',
  to: 'nas',
  state: 'copying',
  filesDone: 1,
  filesTotal: 4,
  bytesDone: 500_000,
  bytesTotal: 2_000_000,
  ...over,
});

const countCalls = (fetch: ReturnType<typeof routeFetch>, path: string) =>
  fetch.mock.calls.filter(([url]) => url === path).length;

beforeEach(() => {
  activateLocale('en');
  FakeEventSource.instances = [];
  Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' });
  vi.stubGlobal('EventSource', FakeEventSource);
});

afterEach(() => {
  resetAdminEvents();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' });
});

describe('Hosting Admin SSE integration', () => {
  it('opens one SSE stream only for Admins and closes it when leaving /admin', async () => {
    const basicFetch = routeFetch({ '/api/me': { sub: 'u2', email: 'fan@example.com', role: 'basic' } });
    const basic = renderAdmin('/admin/books');
    expect((await screen.findByRole('alert')).textContent).toContain('Only an Admin can open this page.');
    expect(FakeEventSource.instances).toHaveLength(0);
    expect(basicFetch.mock.calls.some(([url]) => String(url).startsWith('/api/admin/'))).toBe(false);
    basic.unmount();

    routeFetch({
      '/api/me': { sub: 'u1', name: 'Admin', email: 'admin@example.com', role: 'admin' },
      '/api/admin/studios': { studios: [], code: { id: '', state: 'none', secondsLeft: 0 }, sharedToken: false },
      '/api/admin/storage-kinds': { kinds: [] },
      '/api/admin/storages': { storages: [storage()], status: { state: 'ready', readOnly: false, hasMasterKey: true } },
      '/api/admin/books': { books: [book] },
    });
    const admin = renderAdmin('/admin/books');
    expect(await screen.findByText('Dune')).toBeTruthy();
    expect(FakeEventSource.instances).toHaveLength(1);
    expect(FakeEventSource.last.url).toBe('/api/admin/events');
    admin.unmount();
    expect(FakeEventSource.last.closed).toBe(true);
  });

  it('useAudioMoves consumes inline moves, pauses 3s polling while connected, resumes on disconnect, and calls onChange on settle', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const onChange = vi.fn(async () => {});
    const fetch = routeFetch({
      '/api/admin/audio-moves': { moves: [move({ state: 'copying', bytesDone: 100 })] },
    });

    const { result, unmount } = renderHook(() => useAudioMoves(true, onChange));
    await waitFor(() => expect(result.current.moves).toHaveLength(1));
    expect(countCalls(fetch, '/api/admin/audio-moves')).toBe(1);

    const es = FakeEventSource.last;
    act(() => es.open());

    // Connected: 3s poll is paused.
    await act(() => vi.advanceTimersByTimeAsync(9_000));
    expect(countCalls(fetch, '/api/admin/audio-moves')).toBe(1);

    // Inline progress update does not hit REST or fire onChange.
    act(() => es.send('moves', JSON.stringify({ moves: [move({ state: 'copying', bytesDone: 1_000_000, filesDone: 2 })] })));
    expect(result.current.moves?.[0].bytesDone).toBe(1_000_000);
    expect(onChange).not.toHaveBeenCalled();

    // Settled transition fires onChange.
    act(() => es.send('moves', JSON.stringify({ moves: [move({ state: 'done', bytesDone: 2_000_000, filesDone: 4 })] })));
    expect(result.current.moves?.[0].state).toBe('done');
    expect(onChange).toHaveBeenCalledTimes(1);

    // Back to active, then disconnect -> 3s poll resumes.
    act(() => es.send('moves', JSON.stringify({ moves: [move({ id: 2, state: 'copying' })] })));
    act(() => es.fail());
    await act(() => vi.advanceTimersByTimeAsync(3_000));
    expect(countCalls(fetch, '/api/admin/audio-moves')).toBe(2);

    // Reconnect triggers one-shot REST resync.
    act(() => es.open());
    await waitFor(() => expect(countCalls(fetch, '/api/admin/audio-moves')).toBe(3));

    unmount();
  });

  it('useAudioMoves drops stale REST responses arriving after newer inline SSE moves', async () => {
    let resolveRest: (res: Response) => void = () => {};
    let call = 0;
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => {
        call++;
        if (call === 1) {
          return new Promise<Response>((resolve) => {
            resolveRest = resolve;
          });
        }
        return new Response(JSON.stringify({ moves: [] }), { headers: { 'Content-Type': 'application/json' } });
      }),
    );

    const onChange = vi.fn(async () => {});
    const { result, unmount } = renderHook(() => useAudioMoves(true, onChange));
    await waitFor(() => expect(call).toBe(1));

    act(() => FakeEventSource.last.send('moves', JSON.stringify({ moves: [move({ state: 'done', bytesDone: 2_000_000 })] })));
    expect(result.current.moves?.[0].state).toBe('done');

    await act(async () => {
      resolveRest(new Response(JSON.stringify({ moves: [move({ state: 'copying', bytesDone: 100 })] }), { headers: { 'Content-Type': 'application/json' } }));
    });
    expect(result.current.moves?.[0].state).toBe('done');
    unmount();
  });

  it('useStudios pauses 3s polling while connected, keeps 1s countdown tick, refetches on studios event, and resyncs on reconnect/visible', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const fetch = routeFetch({
      '/api/admin/studios': { studios: [], code: { id: 'p1', state: 'active', secondsLeft: 300 }, sharedToken: false },
      'POST /api/admin/pairing-code': { code: 'ABCD-EFGH', id: 'p1', secondsLeft: 300 },
    });

    const { result, unmount } = renderHook(() => useStudios());
    await waitFor(() => expect(result.current.state.status).toBe('ready'));
    expect(countCalls(fetch, '/api/admin/studios')).toBe(1);

    await act(async () => {
      await result.current.create();
    });
    expect(result.current.code?.secondsLeft).toBe(300);
    expect(countCalls(fetch, '/api/admin/studios')).toBe(2);

    const es = FakeEventSource.last;
    act(() => es.open());

    // Connected: 1s countdown still ticks, 3s polling is paused.
    await act(() => vi.advanceTimersByTimeAsync(3_000));
    expect(result.current.code?.secondsLeft).toBe(297);
    expect(countCalls(fetch, '/api/admin/studios')).toBe(2);

    // `studios` invalidation event triggers refetch immediately.
    act(() => es.send('studios', '{}'));
    await waitFor(() => expect(countCalls(fetch, '/api/admin/studios')).toBe(3));

    // Disconnect -> 3s polling resumes.
    act(() => es.fail());
    await act(() => vi.advanceTimersByTimeAsync(3_000));
    expect(countCalls(fetch, '/api/admin/studios')).toBe(4);

    // Reconnect triggers resync.
    act(() => es.open());
    await waitFor(() => expect(countCalls(fetch, '/api/admin/studios')).toBe(5));

    // Hide + show triggers resync.
    act(() => setVisibility('hidden'));
    act(() => setVisibility('visible'));
    await waitFor(() => expect(countCalls(fetch, '/api/admin/studios')).toBe(6));

    unmount();
  });

  it('useAdminLibrary applies inline freeing, reloads when freeing hits 0, refetches on books/storages events, and pauses 15s poll while connected', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const fetch = routeFetch({
      '/api/admin/storages': { storages: [storage({ freeingBytes: 2_000_000 })] },
      '/api/admin/books': { books: [book] },
      '/api/admin/storages/freeing': { freeing: { main: 1_000_000 } },
    });

    const { result, unmount } = renderHook(() => useAdminLibrary());
    await waitFor(() => expect(result.current.storages?.[0].freeingBytes).toBe(2_000_000));
    expect(countCalls(fetch, '/api/admin/storages')).toBe(1);
    expect(countCalls(fetch, '/api/admin/books')).toBe(1);

    const es = FakeEventSource.last;
    act(() => es.open());

    // Connected: 15s freeing poll is paused.
    await act(() => vi.advanceTimersByTimeAsync(15_000));
    expect(countCalls(fetch, '/api/admin/storages/freeing')).toBe(0);

    // Inline freeing update changes freeingBytes without REST calls.
    act(() => es.send('freeing', JSON.stringify({ freeing: { main: 500_000 } })));
    expect(result.current.storages?.[0].freeingBytes).toBe(500_000);
    expect(countCalls(fetch, '/api/admin/storages')).toBe(1);

    // Inline freeing dropping to 0 triggers reload of Storages and Books.
    act(() => es.send('freeing', JSON.stringify({ freeing: {} })));
    await waitFor(() => expect(countCalls(fetch, '/api/admin/storages')).toBe(2));
    expect(countCalls(fetch, '/api/admin/books')).toBe(2);

    // `books` and `storages` invalidation events refetch immediately.
    act(() => es.send('books', '{}'));
    await waitFor(() => expect(countCalls(fetch, '/api/admin/books')).toBe(3));
    act(() => es.send('storages', '{}'));
    await waitFor(() => expect(countCalls(fetch, '/api/admin/storages')).toBe(4));

    // Disconnect while freeing -> 15s freeing poll resumes.
    act(() => es.send('freeing', JSON.stringify({ freeing: { main: 900_000 } })));
    act(() => es.fail());
    await act(() => vi.advanceTimersByTimeAsync(15_000));
    await waitFor(() => expect(countCalls(fetch, '/api/admin/storages/freeing')).toBe(1));

    // Reconnect triggers resync.
    act(() => es.open());
    await waitFor(() => expect(countCalls(fetch, '/api/admin/storages')).toBe(5));

    unmount();
  });

  it('useAdminLibrary ignores inline freeing when storages have not loaded yet and overlays it when initial load resolves', async () => {
    let resolveStorages: (res: Response) => void = () => {};
    let storageCalls = 0;
    const json = (body: unknown) => new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } });
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url === '/api/admin/books') return json({ books: [book] });
        if (url === '/api/admin/storages') {
          storageCalls++;
          if (storageCalls === 1) {
            return new Promise<Response>((resolve) => {
              resolveStorages = resolve;
            });
          }
          return json({ storages: [storage({ freeingBytes: 0, usedBytes: 800_000 })] });
        }
        return new Response(null, { status: 404 });
      }),
    );

    const { result, unmount } = renderHook(() => useAdminLibrary());
    await waitFor(() => expect(storageCalls).toBe(1));

    // Completion arrives while initial GET /api/admin/storages is still in flight.
    act(() => FakeEventSource.last.send('freeing', JSON.stringify({ freeing: {} })));
    expect(result.current.storages).toBeNull();

    // Slow initial response arrives with stale non-zero freeingBytes: overlay clears it and triggers follow-up load.
    await act(async () => {
      resolveStorages(json({ storages: [storage({ freeingBytes: 2_000_000, usedBytes: 1_000_000 })] }));
    });
    await waitFor(() => expect(storageCalls).toBe(2));
    await waitFor(() => expect(result.current.storages?.[0].usedBytes).toBe(800_000));
    expect(result.current.storages?.[0].freeingBytes).toBe(0);
    unmount();
  });

  it('useAdminLibrary overlays newer non-zero SSE freeing over a slow in-flight load', async () => {
    let resolveStorages: (res: Response) => void = () => {};
    let storageCalls = 0;
    const json = (body: unknown) => new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } });
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url === '/api/admin/books') return json({ books: [book] });
        if (url === '/api/admin/storages') {
          storageCalls++;
          return new Promise<Response>((resolve) => {
            resolveStorages = resolve;
          });
        }
        return new Response(null, { status: 404 });
      }),
    );

    const { result, unmount } = renderHook(() => useAdminLibrary());
    await waitFor(() => expect(storageCalls).toBe(1));

    act(() => FakeEventSource.last.send('freeing', JSON.stringify({ freeing: { main: 500_000 } })));
    await act(async () => {
      resolveStorages(json({ storages: [storage({ freeingBytes: 2_000_000 })] }));
    });
    expect(result.current.storages?.[0].freeingBytes).toBe(500_000);
    expect(storageCalls).toBe(1);
    unmount();
  });

  it('AdminShell closes SSE and stops resyncs when /api/admin/studios returns 403', async () => {
    const fetch = routeFetch({
      '/api/me': 404,
      '/api/admin/studios': 403,
      '/api/admin/storages': 403,
      '/api/admin/books': 403,
      '/api/admin/storage-kinds': 403,
    });
    const admin = renderAdmin('/admin/books');
    expect((await screen.findByRole('alert')).textContent).toContain('Only an Admin can open this page.');
    expect(FakeEventSource.instances).toHaveLength(1);
    expect(FakeEventSource.last.closed).toBe(true);

    const studiosBefore = countCalls(fetch, '/api/admin/studios');
    act(() => setVisibility('hidden'));
    act(() => setVisibility('visible'));
    expect(FakeEventSource.instances).toHaveLength(1);
    expect(countCalls(fetch, '/api/admin/studios')).toBe(studiosBefore);
    admin.unmount();
  });
});

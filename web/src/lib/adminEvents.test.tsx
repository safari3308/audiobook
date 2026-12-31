import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import type { AudioMove } from '../api/admin';
import { FakeEventSource } from '../test/fakeEventSource';
import {
  onAdminFreeing,
  onAdminMoves,
  onAdminTopic,
  resetAdminEvents,
  useAdminEvents,
} from './adminEvents';

function setVisibility(state: DocumentVisibilityState) {
  Object.defineProperty(document, 'visibilityState', {
    configurable: true,
    value: state,
  });
  document.dispatchEvent(new Event('visibilitychange'));
}

const sampleMove: AudioMove = {
  id: 1,
  book: 'b1',
  title: 'Dune',
  from: 'main',
  to: 'nas',
  state: 'copying',
  filesDone: 1,
  filesTotal: 4,
  bytesDone: 500,
  bytesTotal: 2000,
};

beforeEach(() => {
  FakeEventSource.instances = [];
  Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' });
  vi.stubGlobal('EventSource', FakeEventSource);
});

afterEach(() => {
  resetAdminEvents();
  vi.unstubAllGlobals();
  Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' });
});

describe('adminEvents', () => {
  it('shares one stream, tracks connected state, and closes when the last subscriber unmounts', () => {
    const a = renderHook(() => useAdminEvents());
    const b = renderHook(() => useAdminEvents());

    expect(FakeEventSource.instances).toHaveLength(1);
    expect(FakeEventSource.last.url).toBe('/api/admin/events');
    expect(a.result.current.connected).toBe(false);
    expect(a.result.current.resyncTick).toBe(0);

    act(() => FakeEventSource.last.open());
    expect(b.result.current.connected).toBe(true);
    expect(b.result.current.resyncTick).toBe(0);

    a.unmount();
    expect(FakeEventSource.last.closed).toBe(false);

    b.unmount();
    expect(FakeEventSource.last.closed).toBe(true);
  });

  it('closes immediately when hidden, reopens on visible, and bumps resyncTick once', () => {
    const { result, unmount } = renderHook(() => useAdminEvents());
    const first = FakeEventSource.last;
    act(() => first.open());
    expect(result.current.connected).toBe(true);
    expect(result.current.resyncTick).toBe(0);

    act(() => setVisibility('hidden'));
    expect(first.closed).toBe(true);
    expect(result.current.connected).toBe(false);
    expect(FakeEventSource.instances).toHaveLength(1);

    act(() => setVisibility('visible'));
    expect(FakeEventSource.instances).toHaveLength(2);
    expect(result.current.resyncTick).toBe(1);

    const second = FakeEventSource.last;
    act(() => second.open());
    expect(result.current.connected).toBe(true);
    // Returning to visible already bumped resyncTick; the fresh open must not double-resync.
    expect(result.current.resyncTick).toBe(1);

    // Duplicate visibilitychange while visible is a no-op.
    act(() => setVisibility('visible'));
    expect(FakeEventSource.instances).toHaveLength(2);
    expect(result.current.resyncTick).toBe(1);

    unmount();
  });

  it('does not open while mounted hidden and opens once visible', () => {
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'hidden' });
    const { result, unmount } = renderHook(() => useAdminEvents());
    expect(FakeEventSource.instances).toHaveLength(0);
    expect(result.current.connected).toBe(false);

    act(() => setVisibility('visible'));
    expect(FakeEventSource.instances).toHaveLength(1);
    expect(result.current.resyncTick).toBe(1);

    act(() => FakeEventSource.last.open());
    expect(result.current.connected).toBe(true);
    expect(result.current.resyncTick).toBe(1);

    unmount();
  });

  it('increments resyncTick on reconnect after a transient error', () => {
    const { result, unmount } = renderHook(() => useAdminEvents());
    const es = FakeEventSource.last;

    act(() => es.open());
    expect(result.current.connected).toBe(true);
    expect(result.current.resyncTick).toBe(0);

    act(() => es.fail());
    expect(es.closed).toBe(false);
    expect(result.current.connected).toBe(false);

    act(() => es.open());
    expect(result.current.connected).toBe(true);
    expect(result.current.resyncTick).toBe(1);

    unmount();
  });

  it('stops retrying on readyState === 2 (401/403/429/503) without tight loops', () => {
    const { result, unmount } = renderHook(() => useAdminEvents());
    const first = FakeEventSource.last;
    act(() => first.open());
    expect(result.current.connected).toBe(true);

    act(() => {
      first.readyState = 2;
      first.fail();
    });
    expect(first.closed).toBe(true);
    expect(result.current.connected).toBe(false);
    expect(FakeEventSource.instances).toHaveLength(1);

    // A second subscriber while still visible must not reopen into a tight loop.
    const second = renderHook(() => useAdminEvents());
    expect(FakeEventSource.instances).toHaveLength(1);

    // Visibility hidden -> visible clears the block and tries again.
    act(() => setVisibility('hidden'));
    act(() => setVisibility('visible'));
    expect(FakeEventSource.instances).toHaveLength(2);
    expect(result.current.resyncTick).toBe(1);

    // Also unblocking on full unmount + remount.
    act(() => {
      FakeEventSource.last.readyState = 2;
      FakeEventSource.last.fail();
    });
    second.unmount();
    unmount();

    const third = renderHook(() => useAdminEvents());
    expect(FakeEventSource.instances).toHaveLength(3);
    third.unmount();
  });

  it('parses inline moves/freeing payloads, ignores malformed data, and notifies topic listeners', () => {
    const movesCb = vi.fn();
    const freeingCb = vi.fn();
    const booksCb = vi.fn();
    const storagesCb = vi.fn();
    const studiosCb = vi.fn();

    const offMoves = onAdminMoves(movesCb);
    const offFreeing = onAdminFreeing(freeingCb);
    const offBooks = onAdminTopic('books', booksCb);
    const offStorages = onAdminTopic('storages', storagesCb);
    const offStudios = onAdminTopic('studios', studiosCb);

    const { result, unmount } = renderHook(() => useAdminEvents());
    const es = FakeEventSource.last;

    act(() => {
      es.send('moves', 'not-json');
      es.send('moves', JSON.stringify({ moves: 'bad' }));
      es.send('moves', JSON.stringify({ moves: [sampleMove] }));
      es.send('freeing', 'not-json');
      es.send('freeing', JSON.stringify({ freeing: [] }));
      es.send('freeing', JSON.stringify({ freeing: { main: 'bad' } }));
      es.send('freeing', JSON.stringify({ freeing: { main: 1024 } }));
      es.send('books', '{}');
      es.send('storages', '{}');
      es.send('studios', '{}');
    });

    expect(movesCb).toHaveBeenCalledTimes(1);
    expect(movesCb).toHaveBeenCalledWith([sampleMove]);
    expect(result.current.moves).toEqual([sampleMove]);

    expect(freeingCb).toHaveBeenCalledTimes(1);
    expect(freeingCb).toHaveBeenCalledWith({ main: 1024 });
    expect(result.current.freeing).toEqual({ main: 1024 });

    expect(booksCb).toHaveBeenCalledTimes(1);
    expect(storagesCb).toHaveBeenCalledTimes(1);
    expect(studiosCb).toHaveBeenCalledTimes(1);

    offMoves();
    offFreeing();
    offBooks();
    offStorages();
    offStudios();

    act(() => {
      es.send('moves', JSON.stringify({ moves: [] }));
      es.send('freeing', JSON.stringify({ freeing: {} }));
      es.send('books', '{}');
      es.send('storages', '{}');
      es.send('studios', '{}');
    });

    expect(movesCb).toHaveBeenCalledTimes(1);
    expect(freeingCb).toHaveBeenCalledTimes(1);
    expect(booksCb).toHaveBeenCalledTimes(1);
    expect(storagesCb).toHaveBeenCalledTimes(1);
    expect(studiosCb).toHaveBeenCalledTimes(1);

    unmount();
  });

  it('stays disconnected without EventSource and still bumps resyncTick on visibility return', () => {
    vi.unstubAllGlobals();
    const { result, unmount } = renderHook(() => useAdminEvents());
    expect(result.current.connected).toBe(false);
    expect(result.current.resyncTick).toBe(0);

    act(() => setVisibility('hidden'));
    act(() => setVisibility('visible'));
    expect(result.current.connected).toBe(false);
    expect(result.current.resyncTick).toBe(1);
    unmount();
  });
});

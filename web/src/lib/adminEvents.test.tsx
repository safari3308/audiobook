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
  vi.useRealTimers();
  vi.unstubAllGlobals();
  Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' });
});

describe('adminEvents', () => {
  it('shares one stream, tracks connected state, and closes when the last subscriber unmounts', () => {
    const a = renderHook(() => useAdminEvents());
    const b = renderHook(() => useAdminEvents());

    expect(FakeEventSource.instances).toHaveLength(1);
    expect(FakeEventSource.last.url).toBe('/api/admin/events');
    expect(a.result.current).toEqual({ connected: false, resyncTick: 0 });

    act(() => FakeEventSource.last.open());
    expect(b.result.current).toEqual({ connected: true, resyncTick: 0 });

    a.unmount();
    expect(FakeEventSource.last.closed).toBe(false);

    b.unmount();
    expect(FakeEventSource.last.closed).toBe(true);
  });

  it('closes immediately when disabled via enabled=false', () => {
    const { result, rerender, unmount } = renderHook(({ enabled }) => useAdminEvents(enabled), {
      initialProps: { enabled: true },
    });
    const es = FakeEventSource.last;
    act(() => es.open());
    expect(result.current.connected).toBe(true);

    rerender({ enabled: false });
    expect(es.closed).toBe(true);
    expect(result.current).toEqual({ connected: false, resyncTick: 0 });

    act(() => setVisibility('hidden'));
    act(() => setVisibility('visible'));
    expect(FakeEventSource.instances).toHaveLength(1);
    unmount();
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

  it('retries readyState === 2 with bounded exponential backoff, resets on open, and retries on online', () => {
    vi.useFakeTimers();
    const { result, unmount } = renderHook(() => useAdminEvents());
    const failClosed = () => {
      FakeEventSource.last.readyState = 2;
      FakeEventSource.last.fail();
    };

    act(() => FakeEventSource.last.open());
    expect(result.current).toEqual({ connected: true, resyncTick: 0 });

    // 1st failure: 5s backoff, no immediate reopen.
    act(failClosed);
    expect(FakeEventSource.last.closed).toBe(true);
    expect(result.current.connected).toBe(false);
    expect(FakeEventSource.instances).toHaveLength(1);

    act(() => vi.advanceTimersByTime(4_999));
    expect(FakeEventSource.instances).toHaveLength(1);
    act(() => vi.advanceTimersByTime(1));
    expect(FakeEventSource.instances).toHaveLength(2);

    // 2nd failure: 10s backoff.
    act(failClosed);
    act(() => vi.advanceTimersByTime(9_999));
    expect(FakeEventSource.instances).toHaveLength(2);
    act(() => vi.advanceTimersByTime(1));
    expect(FakeEventSource.instances).toHaveLength(3);

    // 3rd failure: 20s backoff, interrupted by browser `online` event.
    act(failClosed);
    act(() => window.dispatchEvent(new Event('online')));
    expect(FakeEventSource.instances).toHaveLength(4);

    // Recovery open bumps resyncTick and resets backoff to 5s.
    act(() => FakeEventSource.last.open());
    expect(result.current).toEqual({ connected: true, resyncTick: 1 });

    // Verify backoff reset to 5s.
    act(failClosed);
    act(() => vi.advanceTimersByTime(5_000));
    expect(FakeEventSource.instances).toHaveLength(5);

    // Backoff timer cancels when hidden and does not fire in background.
    act(failClosed);
    act(() => setVisibility('hidden'));
    act(() => vi.advanceTimersByTime(60_000));
    expect(FakeEventSource.instances).toHaveLength(5);

    // Returning to visible reopens immediately and bumps resyncTick.
    act(() => setVisibility('visible'));
    expect(FakeEventSource.instances).toHaveLength(6);
    expect(result.current.resyncTick).toBe(2);

    // Verify backoff timer cancels cleanly on unmount.
    act(failClosed);
    unmount();
    act(() => vi.advanceTimersByTime(60_000));
    expect(FakeEventSource.instances).toHaveLength(6);
  });

  it('caps exponential backoff at 30s', () => {
    vi.useFakeTimers();
    const { unmount } = renderHook(() => useAdminEvents());
    const failClosed = () => {
      FakeEventSource.last.readyState = 2;
      FakeEventSource.last.fail();
    };
    const delays = [5_000, 10_000, 20_000, 30_000, 30_000];
    let expected = 1;
    for (const delay of delays) {
      act(failClosed);
      act(() => vi.advanceTimersByTime(delay - 1));
      expect(FakeEventSource.instances).toHaveLength(expected);
      act(() => vi.advanceTimersByTime(1));
      expected++;
      expect(FakeEventSource.instances).toHaveLength(expected);
    }
    unmount();
  });

  it('delivers inline moves/freeing via callbacks without notifying store subscribers and fires topic listeners', () => {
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
    const before = result.current;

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

    // Store snapshot reference stays unchanged on inline/topic events.
    expect(result.current).toBe(before);

    expect(movesCb).toHaveBeenCalledTimes(1);
    expect(movesCb).toHaveBeenCalledWith([sampleMove]);

    expect(freeingCb).toHaveBeenCalledTimes(1);
    expect(freeingCb).toHaveBeenCalledWith({ main: 1024 });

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

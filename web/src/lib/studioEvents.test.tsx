import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import { useStudioEvents } from './studioEvents';
import { FakeEventSource } from '../test/fakeEventSource';

beforeEach(() => {
  FakeEventSource.instances = [];
  vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => vi.unstubAllGlobals());

describe('useStudioEvents', () => {
  it('shares one stream, tracks connection and closes with the last subscriber', () => {
    const a = renderHook(() => useStudioEvents());
    const b = renderHook(() => useStudioEvents());
    expect(FakeEventSource.instances).toHaveLength(1);
    expect(FakeEventSource.last.url).toBe('/api/studio/events');
    expect(a.result.current.connected).toBe(false);
    act(() => FakeEventSource.last.open());
    expect(b.result.current.connected).toBe(true);
    act(() => FakeEventSource.last.fail());
    expect(a.result.current.connected).toBe(false);
    a.unmount();
    expect(FakeEventSource.last.closed).toBe(false);
    b.unmount();
    expect(FakeEventSource.last.closed).toBe(true);
  });

  it('collects events, ignores duplicates and bad data, empties on cleared', () => {
    const { result, unmount } = renderHook(() => useStudioEvents());
    const es = FakeEventSource.last;
    act(() => {
      es.emit({ seq: 1, kind: 'job-started', bookId: 'b' });
      es.emit({ seq: 1, kind: 'job-started', bookId: 'b' });
      es.emit({ seq: 2, kind: 'chunk-done', bookId: 'b' }, 'not json');
      es.emit({ seq: 2, kind: 'chunk-done', bookId: 'b' });
    });
    expect(result.current.events.map((e) => e.seq)).toEqual([1, 2]);
    act(() => es.emit({ seq: 3, kind: 'cleared' }));
    expect(result.current.events).toEqual([]);
    unmount();
  });

  it('takes the whole list of every connection, so nothing is missing or twice', () => {
    const { result, unmount } = renderHook(() => useStudioEvents());
    const es = FakeEventSource.last;
    // The first list, then an entry that was already in it, then a new one.
    act(() => {
      es.snapshot([{ seq: 4, kind: 'job-started' }, { seq: 5, kind: 'chunk-done' }]);
      es.emit({ seq: 5, kind: 'chunk-done' });
      es.emit({ seq: 6, kind: 'chunk-done' });
    });
    expect(result.current.events.map((e) => e.seq)).toEqual([4, 5, 6]);
    expect(result.current.run).toBe('run-1');
    // A lost connection that missed more than it saw.
    act(() => es.snapshot([{ seq: 300, kind: 'chunk-done' }, { seq: 301, kind: 'chunk-done' }]));
    expect(result.current.events.map((e) => e.seq)).toEqual([300, 301]);
    // A restart with the same numbers, and with higher ones.
    act(() => es.snapshot([{ seq: 1, kind: 'studio-started' }], 'run-2'));
    expect(result.current.events.map((e) => e.kind)).toEqual(['studio-started']);
    expect(result.current.run).toBe('run-2');
    act(() => es.emit({ seq: 2, kind: 'export-done' }));
    expect(result.current.events.map((e) => e.seq)).toEqual([1, 2]);
    // Cleared while the tab was disconnected.
    act(() => es.snapshot([], 'run-2'));
    expect(result.current.events).toEqual([]);
    act(() => {
      es.emit({ seq: 1, kind: 'export-done' });
      es.send('snapshot', 'not json');
    });
    expect(result.current.events.map((e) => e.seq)).toEqual([1]);
    unmount();
  });

  it('does not take back an entry after the list was emptied', () => {
    const { result, unmount } = renderHook(() => useStudioEvents());
    const es = FakeEventSource.last;
    act(() => {
      es.snapshot([{ seq: 7, kind: 'export-done' }]);
      es.emit({ seq: 8, kind: 'cleared' });
      es.emit({ seq: 7, kind: 'export-done' });
    });
    expect(result.current.events).toEqual([]);
    unmount();
  });

  it('is offline without EventSource', () => {
    vi.unstubAllGlobals();
    const { result, unmount } = renderHook(() => useStudioEvents());
    expect(result.current).toEqual({ events: [], cleared: [], run: '', connected: false });
    unmount();
  });
});

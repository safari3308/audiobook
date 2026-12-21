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

  it('keeps only the newest 200 and restarts numbering after a server restart', () => {
    const { result, unmount } = renderHook(() => useStudioEvents());
    const es = FakeEventSource.last;
    act(() => {
      for (let i = 1; i <= 230; i++) es.emit({ seq: i, kind: 'chunk-done', bookId: 'b' });
    });
    expect(result.current.events).toHaveLength(200);
    expect(result.current.events[0].seq).toBe(31);
    act(() => es.emit({ seq: 1, kind: 'job-started', bookId: 'b' }));
    expect(result.current.events.map((e) => e.seq)).toEqual([1]);
    unmount();
  });

  it('is offline without EventSource', () => {
    vi.unstubAllGlobals();
    const { result, unmount } = renderHook(() => useStudioEvents());
    expect(result.current).toEqual({ events: [], connected: false });
    unmount();
  });
});

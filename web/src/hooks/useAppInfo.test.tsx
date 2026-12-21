import { afterEach, describe, expect, it, vi } from 'vitest';
import { renderHook, waitFor } from '@testing-library/react';
import { useAppInfo } from './useAppInfo';

afterEach(() => vi.unstubAllGlobals());

describe('useAppInfo', () => {
  it('moves from loading to ready', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ mode: 'studio', version: 'x' }))));
    const { result } = renderHook(() => useAppInfo());
    expect(result.current.status).toBe('loading');
    await waitFor(() => expect(result.current.status).toBe('ready'));
    expect(result.current).toMatchObject({ info: { mode: 'studio' } });
  });

  it('reports an error message', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 503 })));
    const { result } = renderHook(() => useAppInfo());
    await waitFor(() => expect(result.current.status).toBe('error'));
    expect(result.current).toMatchObject({ message: expect.stringContaining('503') });
  });

  it('reports a non-Error rejection', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => Promise.reject('boom')));
    const { result } = renderHook(() => useAppInfo());
    await waitFor(() => expect(result.current).toMatchObject({ status: 'error', message: 'boom' }));
  });

  it('still works when storage throws', async () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('denied');
    });
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('denied');
    });
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ mode: 'studio', version: 'x' }))));
    const ok = renderHook(() => useAppInfo());
    await waitFor(() => expect(ok.result.current.status).toBe('ready'));
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 503 })));
    const failed = renderHook(() => useAppInfo());
    await waitFor(() => expect(failed.result.current.status).toBe('error')); // no remembered mode: the error shows
    vi.restoreAllMocks();
  });

  it('ignores a result that arrives after unmount', async () => {
    let resolve!: (r: Response) => void;
    vi.stubGlobal('fetch', vi.fn(() => new Promise<Response>((r) => (resolve = r))));
    const { unmount } = renderHook(() => useAppInfo());
    unmount();
    resolve(new Response('{}', { status: 500 }));
    await Promise.resolve();
  });
});

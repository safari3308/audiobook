import { afterEach, describe, expect, it, vi } from 'vitest';
import { renderHook, waitFor } from '@testing-library/react';
import { usePublishReadiness } from './usePublishReadiness';

afterEach(() => vi.unstubAllGlobals());

const answer = (ready: number) => new Response(JSON.stringify({ included: 3, ready, notReady: [] }));

describe('usePublishReadiness', () => {
  it('returns null instead of the previous answer while a new check runs', async () => {
    let release: (r: Response) => void = () => {};
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(answer(3))
      .mockImplementationOnce(() => new Promise<Response>((r) => (release = r)));
    vi.stubGlobal('fetch', fetchMock);
    const { result, rerender } = renderHook(({ k }) => usePublishReadiness('b1', k), { initialProps: { k: 'a' } });
    await waitFor(() => expect(result.current?.ready).toBe(3));

    rerender({ k: 'b' });
    expect(result.current).toBeNull(); // the old "all ready" must not stay on screen
    release(answer(1));
    await waitFor(() => expect(result.current?.ready).toBe(1));
  });

  it('is null when the check fails', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{}', { status: 500 })));
    const { result } = renderHook(() => usePublishReadiness('b1', 'a'));
    await waitFor(() => expect(fetchMockCalled()).toBe(true));
    expect(result.current).toBeNull();
  });
});

function fetchMockCalled() {
  return (globalThis.fetch as unknown as { mock: { calls: unknown[] } }).mock.calls.length > 0;
}

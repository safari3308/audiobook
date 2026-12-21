import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import { TTS_RECHECK_MS, useTtsStatus } from './useTtsStatus';

const calls = () => (fetch as unknown as ReturnType<typeof vi.fn>).mock.calls.length;

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ reachable: true, ffmpeg: true, voices: [] }))));
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('useTtsStatus', () => {
  it('waits without asking while the language is unknown', async () => {
    const { result } = renderHook(() => useTtsStatus(null));
    await act(() => vi.advanceTimersByTimeAsync(TTS_RECHECK_MS * 2));
    expect(result.current.status).toBe('loading');
    expect(calls()).toBe(0);
  });

  it('asks again every 30 s, on focus, and when the page becomes visible, but not while hidden', async () => {
    const { result, unmount } = renderHook(() => useTtsStatus('vi'));
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(result.current.status).toBe('ready');
    expect(calls()).toBe(1);
    await act(() => vi.advanceTimersByTimeAsync(TTS_RECHECK_MS));
    expect(calls()).toBe(2);
    await act(async () => void window.dispatchEvent(new Event('focus')));
    expect(calls()).toBe(3);
    const hidden = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    await act(() => vi.advanceTimersByTimeAsync(TTS_RECHECK_MS));
    expect(calls()).toBe(3);
    hidden.mockReturnValue('visible');
    await act(async () => void document.dispatchEvent(new Event('visibilitychange')));
    expect(calls()).toBe(4);
    unmount();
    await act(() => vi.advanceTimersByTimeAsync(TTS_RECHECK_MS * 2));
    expect(calls()).toBe(4);
    hidden.mockRestore();
  });
});

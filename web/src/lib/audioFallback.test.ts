import { afterEach, describe, expect, it, vi } from 'vitest';
import { ANSWER_MS, audioUnreachable, fetchedAudio } from './audioFallback';

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('fetchedAudio', () => {
  it('limits the wait for the answer and not the reading of the body', async () => {
    vi.useFakeTimers();
    Object.assign(URL, { createObjectURL: () => 'blob:x', revokeObjectURL: () => {} });
    let body: (b: Blob) => void = () => {};
    let signal: AbortSignal | null | undefined;
    vi.stubGlobal('fetch', async (_: string, init: RequestInit) => {
      signal = init.signal;
      return { ok: true, blob: () => new Promise<Blob>((done) => (body = done)) };
    });
    const got = fetchedAudio('/a', new AbortController().signal);
    await vi.advanceTimersByTimeAsync(ANSWER_MS * 10);
    expect(signal?.aborted).toBe(false);
    body(new Blob(['x']));
    await expect(got).resolves.toMatchObject({ src: 'blob:x' });
  });

  it('counts a wait that is given up by the caller as nothing', async () => {
    const caller = new AbortController();
    vi.stubGlobal('fetch', (_: string, init: RequestInit) =>
      new Promise((_, reject) => init.signal!.addEventListener('abort', () => reject(new DOMException('', 'AbortError'))))
    );
    const got = fetchedAudio('/a', caller.signal).catch((err: unknown) => err);
    caller.abort();
    expect(audioUnreachable(await got)).toBe(false);
  });
});

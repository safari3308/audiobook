import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { CHECK_TIMEOUT, checkSession, onSignedIn, session, SESSION_CHECK, watchSession } from './session';

const no = () => new Response(JSON.stringify({ code: 'signin_required' }), { status: 401 });
const yes = () => new Response(JSON.stringify({ sub: 'u1', role: 'admin' }), { status: 200 });
const settle = () => new Promise((r) => setTimeout(r, 0));

/** Every request waits until the test answers it, in any order. */
let asked: { url: string; signal?: AbortSignal; answer: (res: Response) => Promise<void> }[];

beforeEach(() => {
  asked = [];
  vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
    return new Promise<Response>((resolve, reject) => {
      const signal = init?.signal ?? undefined;
      signal?.addEventListener('abort', () => reject(signal.reason));
      asked.push({
        url: String(input),
        signal,
        answer: async (res) => {
          resolve(res);
          await settle();
          await settle();
        },
      });
    });
  });
  watchSession();
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

/** Ends the session as the first refused request does. */
async function end() {
  void fetch('/api/studio/books');
  await asked.at(-1)!.answer(no());
  expect(session().ended).toBe(true);
}

describe('answers that come out of order', () => {
  it('does not reopen the notice for a question asked before the sign-in', async () => {
    const back = vi.fn();
    onSignedIn(back);
    await end();
    void checkSession(); // the timer's, held by the proxy
    const stale = asked.at(-1)!;
    window.dispatchEvent(new Event('focus'));
    const fresh = asked.at(-1)!;
    expect(fresh).not.toBe(stale);
    await fresh.answer(yes());
    expect(session().ended).toBe(false);
    await stale.answer(no());
    expect(session().ended).toBe(false);
    expect(back).toHaveBeenCalledOnce();
  });

  it('does not reopen it for any other request sent while the session was ended, or before it ended', async () => {
    void fetch('/api/studio/books/early');
    const early = asked.at(-1)!;
    await end();
    void fetch('/api/studio/books/during');
    const during = asked.at(-1)!;
    void checkSession();
    await asked.at(-1)!.answer(yes());
    await early.answer(no());
    await during.answer(no());
    expect(session().ended).toBe(false);
    await end(); // a request sent now still counts
  });

  it('does not take an old "signed in" for a return', async () => {
    void checkSession();
    const old = asked.at(-1)!;
    await end();
    await old.answer(yes());
    expect(session().ended).toBe(true);
  });
});

describe('a proxy that holds requests', () => {
  it('is asked once at a time, and given up on', async () => {
    const real = AbortSignal.timeout;
    vi.useFakeTimers();
    vi.spyOn(AbortSignal, 'timeout').mockImplementation((ms) => {
      const c = new AbortController();
      setTimeout(() => c.abort(new DOMException('late', 'TimeoutError')), ms);
      return c.signal;
    });
    void fetch('/api/studio/books');
    void asked.at(-1)!.answer(no());
    await vi.advanceTimersByTimeAsync(10);
    expect(session().ended).toBe(true);
    const before = asked.length;
    await vi.advanceTimersByTimeAsync(SESSION_CHECK * 4);
    expect(asked.length).toBe(before + 1);
    await vi.advanceTimersByTimeAsync(CHECK_TIMEOUT);
    expect(asked.length).toBe(before + 2);
    expect(session().ended).toBe(true);
    vi.mocked(AbortSignal.timeout).mockRestore();
    expect(AbortSignal.timeout).toBe(real);
  });
});

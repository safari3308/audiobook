import { afterEach, describe, expect, it, vi } from 'vitest';
import { SignInRequiredError } from './library';
import { progressApi } from './progress';

afterEach(() => vi.unstubAllGlobals());
const reply = (status: number, body?: unknown) => vi.fn(async () => new Response(body === undefined ? null : JSON.stringify(body), { status }));

describe('progressApi', () => {
  it('lists, gets and treats 404 as no progress', async () => {
    vi.stubGlobal('fetch', reply(200, [{ bookId: 'a' }]));
    expect(await progressApi.list()).toEqual([{ bookId: 'a' }]);
    vi.stubGlobal('fetch', reply(404, { error: 'no' }));
    expect(await progressApi.get('a')).toBeNull();
    vi.stubGlobal('fetch', reply(200, { bookId: 'a', revision: 2 }));
    expect((await progressApi.get('a'))?.revision).toBe(2);
  });

  it('turns errors into exceptions, 401 into SignInRequiredError', async () => {
    vi.stubGlobal('fetch', reply(401, { error: 'sign in required' }));
    await expect(progressApi.list()).rejects.toBeInstanceOf(SignInRequiredError);
    vi.stubGlobal('fetch', reply(500));
    await expect(progressApi.get('a')).rejects.toThrow('status 500');
    vi.stubGlobal('fetch', reply(400, { error: 'invalid progress' }));
    await expect(progressApi.put('a', { revision: 0, device: 'd' })).rejects.toThrow('invalid progress');
  });

  it('puts JSON and returns conflicts as a result', async () => {
    const f = reply(200, { bookId: 'a', revision: 1 });
    vi.stubGlobal('fetch', f);
    expect((await progressApi.put('a', { revision: 0, device: 'd' })).kind).toBe('ok');
    const init = (f.mock.calls[0] as unknown as [string, RequestInit])[1];
    expect(init.method).toBe('PUT');
    expect((init.headers as Record<string, string>)['Content-Type']).toBe('application/json');
    vi.stubGlobal('fetch', reply(409, { current: { revision: 5 } }));
    expect(await progressApi.put('a', { revision: 0, device: 'd' })).toEqual({ kind: 'conflict', current: { revision: 5 } });
  });
});

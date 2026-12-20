import { afterEach, describe, expect, it, vi } from 'vitest';
import { OFFLINE_CACHE, SignInRequiredError, cachedOrFetch, fileUrl, libraryApi, manifestUrl } from './library';

afterEach(() => vi.unstubAllGlobals());

const cacheWith = (entries: Record<string, string>) => ({
  open: async (name: string) => {
    expect(name).toBe(OFFLINE_CACHE);
    return { match: async (u: string) => (u in entries ? new Response(entries[u]) : undefined) };
  },
});

describe('library api', () => {
  it('builds escaped URLs', () => {
    expect(fileUrl('b 1', 'audio/c1-01.m4a')).toBe('/api/library/books/b%201/files/audio/c1-01.m4a');
    expect(manifestUrl('b1')).toBe('/api/library/books/b1');
  });

  it('turns a 401 into SignInRequiredError and other failures into ApiError', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: 'sign-in is not set up yet' }), { status: 401 })));
    await expect(libraryApi.list()).rejects.toBeInstanceOf(SignInRequiredError);
    vi.stubGlobal('fetch', vi.fn(async () => new Response('nope', { status: 500 })));
    await expect(libraryApi.list()).rejects.toThrow('Request failed with status 500');
    await expect(libraryApi.manifest('b1')).rejects.toThrow('500');
  });

  it('prefers the network for the manifest and falls back to the offline copy', async () => {
    vi.stubGlobal('caches', cacheWith({ '/api/library/books/b1': JSON.stringify({ id: 'b1', title: 'cached' }) }));
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ id: 'b1', title: 'fresh' }))));
    expect((await libraryApi.manifest('b1')).title).toBe('fresh');
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('offline'); }));
    expect((await libraryApi.manifest('b1')).title).toBe('cached');
    await expect(libraryApi.manifest('other')).rejects.toThrow('offline');
    vi.stubGlobal('caches', undefined);
    await expect(libraryApi.manifest('b1')).rejects.toThrow('offline');
  });

  it('reads files from the offline copy first', async () => {
    vi.stubGlobal('caches', cacheWith({ [fileUrl('b1', 'x.json')]: '{"from":"cache"}' }));
    const fetchMock = vi.fn(async () => new Response('{"from":"network"}'));
    vi.stubGlobal('fetch', fetchMock);
    expect(await libraryApi.json('b1', 'x.json')).toEqual({ from: 'cache' });
    expect(await libraryApi.json('b1', 'y.json')).toEqual({ from: 'network' });
    expect(fetchMock).toHaveBeenCalledTimes(1);
    vi.stubGlobal('fetch', vi.fn(async () => new Response('', { status: 404 })));
    await expect(libraryApi.json('b1', 'z.json')).rejects.toThrow('404');
  });

  it('survives a broken cache store', async () => {
    vi.stubGlobal('caches', { open: async () => { throw new Error('denied'); } });
    vi.stubGlobal('fetch', vi.fn(async () => new Response('ok')));
    expect(await (await cachedOrFetch('/x')).text()).toBe('ok');
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('offline'); }));
    await expect(libraryApi.manifest('b1')).rejects.toThrow('offline');
  });
});

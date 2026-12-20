import { afterEach, describe, expect, it, vi } from 'vitest';
import { fetchInfo } from './info';

afterEach(() => vi.unstubAllGlobals());

function stub(body: unknown, status = 200) {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status })));
}

describe('fetchInfo', () => {
  it('returns the app info', async () => {
    stub({ name: 'audiobook', version: '1.0.0', mode: 'hosting' });
    await expect(fetchInfo()).resolves.toEqual({ name: 'audiobook', version: '1.0.0', mode: 'hosting' });
  });

  it('fills defaults for missing optional fields', async () => {
    stub({ mode: 'studio' });
    await expect(fetchInfo()).resolves.toEqual({ name: 'audiobook', version: '', mode: 'studio' });
  });

  it('rejects an HTTP error', async () => {
    stub({}, 500);
    await expect(fetchInfo()).rejects.toThrow('status 500');
  });

  it('rejects an unknown mode', async () => {
    stub({ mode: 'both' });
    await expect(fetchInfo()).rejects.toThrow('unknown mode');
  });
});

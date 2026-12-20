import { afterEach, describe, expect, it, vi } from 'vitest';
import { registerServiceWorker } from './pwa';

afterEach(() => {
  delete (navigator as unknown as Record<string, unknown>).serviceWorker;
});

describe('registerServiceWorker', () => {
  it('does nothing without service worker support', async () => {
    expect(await registerServiceWorker()).toBe(false);
  });

  it('registers /sw.js', async () => {
    const register = vi.fn(async () => ({}));
    Object.defineProperty(navigator, 'serviceWorker', { value: { register }, configurable: true });
    expect(await registerServiceWorker()).toBe(true);
    expect(register).toHaveBeenCalledWith('/sw.js', { scope: '/' });
  });

  it('reports a failed registration', async () => {
    Object.defineProperty(navigator, 'serviceWorker', { value: { register: async () => { throw new Error('x'); } }, configurable: true });
    expect(await registerServiceWorker()).toBe(false);
  });
});

import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError, booksApi } from './books';
import { routeFetch } from '../test/helpers';

afterEach(() => vi.unstubAllGlobals());

describe('booksApi', () => {
  it('lists and gets books', async () => {
    const f = routeFetch({ '/api/studio/books': [{ id: 'a' }], '/api/studio/books/abc': { id: 'abc' } });
    expect(await booksApi.list()).toEqual([{ id: 'a' }]);
    expect(await booksApi.get('abc')).toEqual({ id: 'abc' });
    expect(f).toHaveBeenCalledTimes(2);
  });

  it('uploads a file as multipart', async () => {
    const f = routeFetch({ 'POST /api/studio/books': (init?: RequestInit) => ({ ok: init?.body instanceof FormData }) });
    const res = await booksApi.upload(new File(['x'], 'a.txt'));
    expect(res).toEqual({ ok: true });
    expect(f).toHaveBeenCalled();
  });

  it('sends JSON bodies and handles empty responses', async () => {
    const seen: string[] = [];
    routeFetch({
      'PUT /api/studio/books/b1': (init?: RequestInit) => {
        seen.push(String(init?.body));
        return {};
      },
      'DELETE /api/studio/books/b1': 204,
      'PATCH /api/studio/books/b1/chapters/c1': {},
      'POST /api/studio/books/b1/chapters/c1/merge-next': 204,
      'POST /api/studio/books/b1/chapters/c1/split': (init?: RequestInit) => {
        seen.push(String(init?.body));
        return { id: 'c2' };
      },
      'PUT /api/studio/books/b1/chapters/c1/paragraphs/2': 204,
      'DELETE /api/studio/books/b1/chapters/c1/paragraphs/2': 204,
      '/api/studio/books/b1/chapters/c1': { id: 'c1' },
    });
    await booksApi.updateMetadata('b1', { title: 't', author: 'a', language: 'en' });
    expect(await booksApi.remove('b1')).toBeUndefined();
    await booksApi.updateChapter('b1', 'c1', { excluded: true });
    expect(await booksApi.mergeNext('b1', 'c1')).toBeUndefined();
    expect(await booksApi.split('b1', 'c1', 3)).toEqual({ id: 'c2' });
    await booksApi.editParagraph('b1', 'c1', 2, 'x');
    await booksApi.deleteParagraph('b1', 'c1', 2);
    expect(await booksApi.chapter('b1', 'c1')).toEqual({ id: 'c1' });
    expect(seen[0]).toContain('"title":"t"');
    expect(seen[1]).toContain('"paragraph":3');
    expect(booksApi.coverUrl('b1')).toBe('/api/studio/books/b1/cover');
  });

  it('turns error responses into ApiError with the server message', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: 'bad file' }), { status: 400 })));
    await expect(booksApi.list()).rejects.toMatchObject({ status: 400, message: 'bad file' });
    vi.stubGlobal('fetch', vi.fn(async () => new Response('oops', { status: 500 })));
    const err = await booksApi.list().catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).message).toContain('500');
  });
});

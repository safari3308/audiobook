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
      '/api/studio/books/b1/chapters/c1': { id: 'c1' },
    });
    await booksApi.updateMetadata('b1', { title: 't', author: 'a', language: 'en' });
    expect(await booksApi.remove('b1')).toBeUndefined();
    await booksApi.updateChapter('b1', 'c1', { choice: 'leaveOut' });
    expect(await booksApi.mergeNext('b1', 'c1')).toBeUndefined();
    expect(await booksApi.chapter('b1', 'c1')).toEqual({ id: 'c1' });
    expect(seen[0]).toContain('"title":"t"');
    expect(booksApi.coverUrl('b1')).toBe('/api/studio/books/b1/cover');
  });

  it('posts a split-book request', async () => {
    let body = '';
    routeFetch({
      'POST /api/studio/books/b1/split-book': (init?: RequestInit) => {
        body = String(init?.body);
        return { books: [{ id: 'b2', title: 'Vol 1' }] };
      },
    });
    const res = await booksApi.splitBook('b1', {
      parts: [{ title: 'Vol 1', startChapterId: 'c1', endChapterId: 'c2', series: 'Saga', seriesIndex: 1 }],
      skipLeaveOut: true,
      addIntroduction: true,
    });
    expect(res.books).toHaveLength(1);
    expect(JSON.parse(body)).toEqual({
      parts: [{ title: 'Vol 1', startChapterId: 'c1', endChapterId: 'c2', series: 'Saga', seriesIndex: 1 }],
      skipLeaveOut: true,
      addIntroduction: true,
    });
  });

  it('gets, previews, and applies chapter Markdown', async () => {
    const bodies: unknown[] = [];
    routeFetch({
      'GET /api/studio/books/b1/chapters/c1/markdown': { version: 'v1', markdown: 'Hello world.' },
      'POST /api/studio/books/b1/chapters/c1/markdown/preview': (init?: RequestInit) => {
        bodies.push(JSON.parse(String(init?.body)));
        return {
          version: 'v1',
          summary: {
            unchanged: 0,
            modified: 1,
            added: 0,
            removed: 0,
            beforeParagraphs: 1,
            afterParagraphs: 1,
            beforeChars: 12,
            afterChars: 11,
            changed: true,
          },
          warnings: { paragraphCountChanged: false, largeShrink: false, audioOutdated: false },
          diff: [{ kind: 'modified', before: 'Hello world.', after: 'Hello work.', beforeIndex: 0, afterIndex: 0 }],
        };
      },
      'POST /api/studio/books/b1/chapters/c1/markdown/apply': (init?: RequestInit) => {
        bodies.push(JSON.parse(String(init?.body)));
        return { id: 'c1', version: 'v2' };
      },
    });
    expect(await booksApi.getChapterMarkdown('b1', 'c1')).toEqual({ version: 'v1', markdown: 'Hello world.' });
    const preview = await booksApi.previewChapterMarkdown('b1', 'c1', 'Hello work.');
    expect(preview.summary.changed).toBe(true);
    const updated = await booksApi.applyChapterMarkdown('b1', 'c1', 'v1', 'Hello work.');
    expect(updated).toMatchObject({ id: 'c1', version: 'v2' });
    expect(bodies).toEqual([{ markdown: 'Hello work.' }, { base: 'v1', markdown: 'Hello work.' }]);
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

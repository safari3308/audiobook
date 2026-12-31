import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { createElement } from 'react';
import { I18nProvider } from '@lingui/react';
import { activateLocale, i18n } from '../i18n';
import type { MarkdownPreview, OpenChapter } from '../api/books';
import { PREVIEW_DEBOUNCE_MS, useMarkdownRoundTrip } from './useMarkdownRoundTrip';

const wrapper = ({ children }: { children: ReactNode }) => createElement(I18nProvider, { i18n }, children);

const changedPreview = (version = 'v1'): MarkdownPreview => ({
  version,
  summary: {
    unchanged: 0,
    modified: 1,
    added: 0,
    removed: 0,
    beforeParagraphs: 1,
    afterParagraphs: 1,
    beforeChars: 10,
    afterChars: 11,
    changed: true,
  },
  warnings: { paragraphCountChanged: false, largeShrink: false, audioOutdated: false },
  diff: [{ kind: 'modified', before: 'Old text.', after: 'New text.', beforeIndex: 0, afterIndex: 0 }],
});

const updatedChapter: OpenChapter = {
  id: 'c1',
  title: 'Chapter 1',
  excluded: false,
  headingTitle: false,
  version: 'v2',
  paragraphs: [{ kind: 'text', sentences: [{ id: 's1', text: 'New text.' }] }],
};

beforeEach(() => {
  activateLocale('en');
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('useMarkdownRoundTrip', () => {
  it('flushes dirty draft before copying Markdown and shows confirmation notice', async () => {
    const order: string[] = [];
    const writeText = vi.fn(async (text: string) => {
      order.push(`copy:${text}`);
    });
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => {
        order.push('fetch');
        return new Response(JSON.stringify({ version: 'v1', markdown: 'Exported MD' }), { status: 200 });
      })
    );

    const flushChapter = vi.fn(async () => {
      order.push('flush');
      return true;
    });
    const onError = vi.fn();
    const { result } = renderHook(
      () => useMarkdownRoundTrip({ bookId: 'b1', flushChapter, onApplied: vi.fn(), onError }),
      { wrapper }
    );

    await act(async () => {
      await result.current.copyMarkdown({ chapterId: 'c1', chapterTitle: 'Chapter 1' });
    });

    expect(order).toEqual(['flush', 'fetch', 'copy:Exported MD']);
    expect(result.current.copyNotice).toBe(true);
    expect(onError).toHaveBeenCalledWith('');
  });

  it('aborts copy and openReplace when flushChapter fails', async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    const flushChapter = vi.fn(async () => false);
    const { result } = renderHook(
      () => useMarkdownRoundTrip({ bookId: 'b1', flushChapter, onApplied: vi.fn(), onError: vi.fn() }),
      { wrapper }
    );

    await act(async () => {
      await result.current.copyMarkdown({ chapterId: 'c1', chapterTitle: 'Chapter 1' });
      await result.current.openReplace({ chapterId: 'c1', chapterTitle: 'Chapter 1' });
    });

    expect(fetchMock).not.toHaveBeenCalled();
    expect(result.current.dialog).toBeNull();
  });

  it('reports clipboard error when copy fails', async () => {
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText: vi.fn(async () => { throw new Error('denied'); }) },
    });
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response(JSON.stringify({ version: 'v1', markdown: 'MD' }), { status: 200 }))
    );
    const onError = vi.fn();
    const { result } = renderHook(
      () => useMarkdownRoundTrip({ bookId: 'b1', flushChapter: async () => true, onApplied: vi.fn(), onError }),
      { wrapper }
    );

    await act(async () => {
      await result.current.copyMarkdown({ chapterId: 'c1', chapterTitle: 'Chapter 1' });
    });
    expect(onError).toHaveBeenLastCalledWith('denied');
    expect(result.current.copyNotice).toBe(false);
  });

  it('opens dialog, debounces preview, and applies changes cleanly', async () => {
    vi.useFakeTimers();
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/markdown')) {
        return new Response(JSON.stringify({ version: 'v1', markdown: 'Old text.' }), { status: 200 });
      }
      if (url.endsWith('/markdown/preview')) {
        return new Response(JSON.stringify(changedPreview('v1')), { status: 200 });
      }
      return new Response(JSON.stringify(updatedChapter), { status: 200 });
    });
    vi.stubGlobal('fetch', fetchMock);
    const onApplied = vi.fn();
    const { result } = renderHook(
      () => useMarkdownRoundTrip({ bookId: 'b1', flushChapter: async () => true, onApplied, onError: vi.fn() }),
      { wrapper }
    );

    await act(async () => {
      await result.current.openReplace({ chapterId: 'c1', chapterTitle: 'Chapter 1' });
    });
    expect(result.current.dialog).toEqual({ chapterId: 'c1', chapterTitle: 'Chapter 1' });
    expect(result.current.baseVersion).toBe('v1');

    act(() => {
      result.current.setMarkdown('New text.');
    });
    expect(result.current.preview).toBeNull();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
    });
    expect(result.current.preview?.summary.modified).toBe(1);

    let ok = false;
    await act(async () => {
      ok = await result.current.apply();
    });
    expect(ok).toBe(true);
    expect(onApplied).toHaveBeenCalledWith(updatedChapter);
    expect(result.current.dialog).toBeNull();
  });

  it('clears preview when markdown becomes blank', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        if (String(input).endsWith('/markdown')) {
          return new Response(JSON.stringify({ version: 'v1', markdown: 'Old.' }), { status: 200 });
        }
        return new Response(JSON.stringify(changedPreview('v1')), { status: 200 });
      })
    );
    const { result } = renderHook(
      () => useMarkdownRoundTrip({ bookId: 'b1', flushChapter: async () => true, onApplied: vi.fn(), onError: vi.fn() }),
      { wrapper }
    );
    await act(async () => {
      await result.current.openReplace({ chapterId: 'c1', chapterTitle: 'Chapter 1' });
    });
    act(() => result.current.setMarkdown('New text.'));
    await act(async () => {
      await result.current.previewNow();
    });
    expect(result.current.preview).not.toBeNull();

    act(() => result.current.setMarkdown('   '));
    expect(result.current.preview).toBeNull();
  });

  it('preserves pasted text on 409 conflict and supports previewing against latest', async () => {
    let previewVersion = 'v1';
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.endsWith('/markdown')) {
          return new Response(JSON.stringify({ version: 'v1', markdown: 'Old.' }), { status: 200 });
        }
        if (url.endsWith('/markdown/preview')) {
          return new Response(JSON.stringify(changedPreview(previewVersion)), { status: 200 });
        }
        return new Response(
          JSON.stringify({
            error: 'chapter changed elsewhere',
            current: { ...updatedChapter, version: 'v3' },
          }),
          { status: 409 }
        );
      })
    );
    const { result } = renderHook(
      () => useMarkdownRoundTrip({ bookId: 'b1', flushChapter: async () => true, onApplied: vi.fn(), onError: vi.fn() }),
      { wrapper }
    );

    await act(async () => {
      await result.current.openReplace({ chapterId: 'c1', chapterTitle: 'Chapter 1' });
    });
    act(() => result.current.setMarkdown('Keep my pasted text.'));
    await act(async () => {
      await result.current.previewNow();
    });

    await act(async () => {
      const ok = await result.current.apply();
      expect(ok).toBe(false);
    });

    expect(result.current.markdown).toBe('Keep my pasted text.');
    expect(result.current.conflict?.message).toBe('chapter changed elsewhere');
    expect(result.current.conflict?.current?.version).toBe('v3');

    previewVersion = 'v3';
    await act(async () => {
      await result.current.resolveConflict();
    });
    expect(result.current.conflict).toBeNull();
    expect(result.current.baseVersion).toBe('v3');
    expect(result.current.markdown).toBe('Keep my pasted text.');
  });

  it('preserves pasted text on 401 session expiration during apply and preview', async () => {
    let phase: 'ok' | 'unauth-apply' | 'unauth-preview' = 'ok';
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.endsWith('/markdown')) {
          return new Response(JSON.stringify({ version: 'v1', markdown: 'Old.' }), { status: 200 });
        }
        if (url.endsWith('/markdown/preview')) {
          if (phase === 'unauth-preview') {
            return new Response(JSON.stringify({ error: 'sign in required' }), { status: 401 });
          }
          return new Response(JSON.stringify(changedPreview('v1')), { status: 200 });
        }
        return new Response(JSON.stringify({ error: 'sign in required' }), { status: 401 });
      })
    );
    const { result } = renderHook(
      () => useMarkdownRoundTrip({ bookId: 'b1', flushChapter: async () => true, onApplied: vi.fn(), onError: vi.fn() }),
      { wrapper }
    );

    await act(async () => {
      await result.current.openReplace({ chapterId: 'c1', chapterTitle: 'Chapter 1' });
    });
    act(() => result.current.setMarkdown('Important pasted text.'));
    await act(async () => {
      await result.current.previewNow();
    });

    phase = 'unauth-apply';
    await act(async () => {
      expect(await result.current.apply()).toBe(false);
    });
    expect(result.current.sessionExpired).toBe(true);
    expect(result.current.markdown).toBe('Important pasted text.');

    phase = 'unauth-preview';
    await act(async () => {
      await result.current.previewNow();
    });
    await waitFor(() => expect(result.current.sessionExpired).toBe(true));
    expect(result.current.markdown).toBe('Important pasted text.');
  });
});

import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { createElement } from 'react';
import { I18nProvider } from '@lingui/react';
import { activateLocale, i18n } from '../i18n';
import type { MarkdownPreview, OpenChapter } from '../api/books';
import { checkSession, resetSession, session, watchSession } from '../lib/session';
import { COPY_NOTICE_MS, PREVIEW_DEBOUNCE_MS, useMarkdownRoundTrip } from './useMarkdownRoundTrip';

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
  resetSession();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('useMarkdownRoundTrip', () => {
  it('flushes dirty draft before copying Markdown and auto-dismisses copy notice', async () => {
    vi.useFakeTimers();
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

    await act(async () => {
      await vi.advanceTimersByTimeAsync(COPY_NOTICE_MS);
    });
    expect(result.current.copyNotice).toBe(false);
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

  it('reports errors on clipboard failure and openReplace export failure', async () => {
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

    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response(JSON.stringify({ error: 'export boom' }), { status: 500 }))
    );
    await act(async () => {
      await result.current.openReplace({ chapterId: 'c1', chapterTitle: 'Chapter 1' });
    });
    expect(onError).toHaveBeenLastCalledWith('export boom');
    expect(result.current.dialog).toBeNull();
  });

  it('opens dialog, debounces preview, blocks apply on stale preview, and aborts in-flight preview on edit', async () => {
    vi.useFakeTimers();
    let resolveFirstPreview!: (res: Response) => void;
    let previewCalls = 0;
    const abortedSignals: boolean[] = [];

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith('/markdown')) {
        return new Response(JSON.stringify({ version: 'v1', markdown: 'Old text.' }), { status: 200 });
      }
      if (url.endsWith('/markdown/preview')) {
        previewCalls++;
        const signal = init?.signal;
        if (signal) {
          signal.addEventListener('abort', () => abortedSignals.push(true));
        }
        if (previewCalls === 1) {
          return new Promise<Response>((resolve) => {
            resolveFirstPreview = resolve;
          });
        }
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

    // Start preview A (stays in flight), then edit to B before A resolves.
    act(() => {
      result.current.setMarkdown('Markdown A');
    });
    act(() => {
      void result.current.previewNow();
    });
    expect(result.current.previewing).toBe(true);

    act(() => {
      result.current.setMarkdown('Markdown B');
    });
    expect(abortedSignals).toHaveLength(1);
    expect(result.current.previewing).toBe(false);

    // Resolving stale A must be ignored.
    await act(async () => {
      resolveFirstPreview(new Response(JSON.stringify(changedPreview('stale')), { status: 200 }));
    });
    expect(result.current.preview).toBeNull();
    expect(result.current.previewedMarkdown).toBe('');

    // Let B's debounced preview resolve.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
    });
    expect(result.current.preview?.summary.modified).toBe(1);
    expect(result.current.previewedMarkdown).toBe('Markdown B');

    // Editing to C invalidates apply until C is previewed.
    act(() => {
      result.current.setMarkdown('Truncated C');
    });
    expect(result.current.previewedMarkdown).toBe('Markdown B');
    await act(async () => {
      expect(await result.current.apply()).toBe(false);
    });
    expect(onApplied).not.toHaveBeenCalled();

    // Preview C and apply cleanly.
    await act(async () => {
      await result.current.previewNow();
    });
    expect(result.current.previewedMarkdown).toBe('Truncated C');
    let ok = false;
    await act(async () => {
      ok = await result.current.apply();
    });
    expect(ok).toBe(true);
    expect(onApplied).toHaveBeenCalledWith(updatedChapter);
    expect(result.current.dialog).toBeNull();
  });

  it('clears preview when markdown becomes blank and closes dialog unless applying', async () => {
    let resolveApply!: (res: Response) => void;
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.endsWith('/markdown')) {
          return new Response(JSON.stringify({ version: 'v1', markdown: 'Old.' }), { status: 200 });
        }
        if (url.endsWith('/markdown/preview')) {
          return new Response(JSON.stringify(changedPreview('v1')), { status: 200 });
        }
        return new Promise<Response>((resolve) => {
          resolveApply = resolve;
        });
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

    // Blank clears preview and previewedMarkdown.
    act(() => result.current.setMarkdown('   '));
    expect(result.current.preview).toBeNull();
    expect(result.current.previewedMarkdown).toBe('');

    // Closing works when idle.
    act(() => result.current.closeReplace());
    expect(result.current.dialog).toBeNull();

    // Closing is ignored while apply is in flight.
    await act(async () => {
      await result.current.openReplace({ chapterId: 'c1', chapterTitle: 'Chapter 1' });
    });
    act(() => result.current.setMarkdown('New text.'));
    await act(async () => {
      await result.current.previewNow();
    });
    let applyPromise!: Promise<boolean>;
    act(() => {
      applyPromise = result.current.apply();
    });
    expect(result.current.applying).toBe(true);
    act(() => result.current.closeReplace());
    expect(result.current.dialog).not.toBeNull();

    await act(async () => {
      resolveApply(new Response(JSON.stringify(updatedChapter), { status: 200 }));
      await applyPromise;
    });
    expect(result.current.dialog).toBeNull();
  });

  it('handles non-401/409 errors during preview and apply without losing pasted text', async () => {
    let phase: 'ok' | 'fail-preview' | 'fail-apply' = 'fail-preview';
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.endsWith('/markdown')) {
          return new Response(JSON.stringify({ version: 'v1', markdown: 'Old.' }), { status: 200 });
        }
        if (url.endsWith('/markdown/preview')) {
          if (phase === 'fail-preview') {
            return new Response(JSON.stringify({ error: 'bad markdown' }), { status: 400 });
          }
          return new Response(JSON.stringify(changedPreview('v1')), { status: 200 });
        }
        return new Response(JSON.stringify({ error: 'disk full' }), { status: 500 });
      })
    );
    const { result } = renderHook(
      () => useMarkdownRoundTrip({ bookId: 'b1', flushChapter: async () => true, onApplied: vi.fn(), onError: vi.fn() }),
      { wrapper }
    );
    await act(async () => {
      await result.current.openReplace({ chapterId: 'c1', chapterTitle: 'Chapter 1' });
    });
    act(() => result.current.setMarkdown('Kept text.'));
    await act(async () => {
      await result.current.previewNow();
    });
    expect(result.current.error).toBe('bad markdown');
    expect(result.current.preview).toBeNull();
    expect(result.current.previewedMarkdown).toBe('');
    expect(result.current.markdown).toBe('Kept text.');

    phase = 'ok';
    await act(async () => {
      await result.current.previewNow();
    });
    phase = 'fail-apply';
    await act(async () => {
      expect(await result.current.apply()).toBe(false);
    });
    expect(result.current.error).toBe('disk full');
    expect(result.current.markdown).toBe('Kept text.');
  });

  it('preserves pasted text on 409 conflict (with and without current) and supports previewing against latest', async () => {
    let previewVersion = 'v1';
    let includeCurrent = true;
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
          JSON.stringify(
            includeCurrent
              ? { error: 'chapter changed elsewhere', current: { ...updatedChapter, version: 'v3' } }
              : { error: 'narration running' }
          ),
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
      expect(await result.current.apply()).toBe(false);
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

    // 409 without `current` (e.g. narration busy) also recovers via preview version sync.
    includeCurrent = false;
    previewVersion = 'v4';
    await act(async () => {
      expect(await result.current.apply()).toBe(false);
    });
    expect(result.current.conflict?.current).toBeUndefined();
    await act(async () => {
      await result.current.resolveConflict();
    });
    expect(result.current.conflict).toBeNull();
    expect(result.current.baseVersion).toBe('v4');
  });

  it('recovers from 401 session expiration on onSignedIn without losing pasted text', async () => {
    let signedIn = true;
    let phase: 'ok' | 'unauth-apply' | 'unauth-preview' = 'ok';
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.endsWith('/api/me')) {
          return new Response(JSON.stringify(signedIn ? { sub: 'u1', email: 'a@b.c', role: 'admin' } : { code: 'signin_required' }), {
            status: signedIn ? 200 : 401,
          });
        }
        if (url.endsWith('/markdown')) {
          return new Response(JSON.stringify({ version: 'v1', markdown: 'Old.' }), { status: 200 });
        }
        if (url.endsWith('/markdown/preview')) {
          if (phase === 'unauth-preview') {
            return new Response(JSON.stringify({ error: 'sign in required', code: 'signin_required' }), { status: 401 });
          }
          return new Response(JSON.stringify(changedPreview('v1')), { status: 200 });
        }
        return new Response(JSON.stringify({ error: 'sign in required', code: 'signin_required' }), { status: 401 });
      })
    );
    watchSession();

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

    // 401 during apply marks session ended via watchSession; signing in again clears the banner.
    phase = 'unauth-apply';
    signedIn = false;
    await act(async () => {
      expect(await result.current.apply()).toBe(false);
    });
    await waitFor(() => {
      expect(result.current.sessionExpired).toBe(true);
      expect(session().ended).toBe(true);
    });
    expect(result.current.markdown).toBe('Important pasted text.');

    signedIn = true;
    await act(async () => {
      await checkSession(true);
    });
    await waitFor(() => expect(result.current.sessionExpired).toBe(false));
    expect(result.current.error).toBe('');
    expect(result.current.previewedMarkdown).toBe('Important pasted text.');

    // 401 during preview clears preview; signing in again automatically re-runs preview.
    phase = 'unauth-preview';
    signedIn = false;
    await act(async () => {
      await result.current.previewNow();
    });
    await waitFor(() => {
      expect(result.current.sessionExpired).toBe(true);
      expect(session().ended).toBe(true);
    });
    expect(result.current.preview).toBeNull();
    expect(result.current.markdown).toBe('Important pasted text.');

    phase = 'ok';
    signedIn = true;
    await act(async () => {
      await checkSession(true);
    });
    await waitFor(() => {
      expect(result.current.sessionExpired).toBe(false);
      expect(result.current.preview?.summary.modified).toBe(1);
    });
    expect(result.current.previewedMarkdown).toBe('Important pasted text.');
  });
});

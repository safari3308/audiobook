import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import type { ConsoleEntry } from '../api/console';
import type { SpellIssue } from '../api/spellcheck';
import { useProofread } from './useProofread';

const llmIssue = (over: Partial<SpellIssue> = {}): SpellIssue => ({
  id: 'p1:0',
  chapterId: 'c1',
  paragraphIndex: 0,
  start: 0,
  end: 5,
  original: 'sử lý',
  suggestions: ['xử lý'],
  reason: 'Contextual confusion',
  source: 'llm',
  kind: 'confusion',
  ...over,
});

const ev = (over: Partial<ConsoleEntry> & { seq: number; kind: string }): ConsoleEntry => ({
  at: '2027-01-01T00:00:00Z',
  level: 'info',
  source: 'text',
  bookId: 'b1',
  chapterId: 'c1',
  ...over,
});

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

beforeEach(() => {
  vi.stubGlobal('fetch', vi.fn());
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('useProofread', () => {
  it('hydrates cached issues on mount and handles start, SSE batch progress, done, and dismiss', async () => {
    const fetchMock = vi.mocked(fetch);
    const i1 = llmIssue({ id: 'p1:0' });
    const i2 = llmIssue({ id: 'p2:1', paragraphIndex: 1, original: 'sắc xuất', suggestions: ['xác suất'] });

    let getCount = 0;
    fetchMock.mockImplementation(async (url, init) => {
      const path = String(url);
      const method = init?.method ?? 'GET';
      if (method === 'GET' && path === '/api/studio/books/b1/chapters/c1/proofread') {
        getCount += 1;
        return jsonResponse({
          chapterId: 'c1',
          model: 'qwen2.5:7b',
          configured: true,
          running: false,
          issues: getCount === 1 ? [i1] : [i1, i2],
        });
      }
      if (method === 'POST' && path === '/api/studio/books/b1/chapters/c1/proofread') {
        const body = JSON.parse(String(init?.body)) as { force: boolean };
        expect(body.force).toBe(true);
        return jsonResponse({ chapterId: 'c1', model: 'qwen2.5:7b', started: true }, 202);
      }
      if (method === 'POST' && path === '/api/studio/books/b1/chapters/c1/proofread/dismiss') {
        const body = JSON.parse(String(init?.body)) as { issueId: string };
        expect(body.issueId).toBe('p1:0');
        return jsonResponse({ dismissed: true });
      }
      throw new Error(`Unexpected fetch ${method} ${path}`);
    });

    const initialEvents: ConsoleEntry[] = [ev({ seq: 1, kind: 'proofread-done' })];
    const { result, rerender } = renderHook(
      ({ events }) => useProofread({ bookId: 'b1', chapterId: 'c1', events }),
      { initialProps: { events: initialEvents } }
    );

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.configured).toBe(true);
    expect(result.current.model).toBe('qwen2.5:7b');
    expect(result.current.issues).toEqual([i1]);
    expect(result.current.running).toBe(false);

    // Start with force=true.
    let started = false;
    await act(async () => {
      started = await result.current.start({ force: true });
    });
    expect(started).toBe(true);
    expect(result.current.running).toBe(true);

    // Incoming batch event updates progress and refreshes cached issues.
    rerender({
      events: [
        ...initialEvents,
        ev({ seq: 2, kind: 'proofread-started', name: 'qwen2.5:7b' }),
        ev({ seq: 3, kind: 'proofread-batch', chunk: 1, chunks: 3, skipped: 2, count: 1, total: 2 }),
      ],
    });
    await waitFor(() => expect(result.current.batch).toEqual({
      current: 1,
      total: 3,
      cachedParagraphs: 2,
      newIssues: 1,
      totalIssues: 2,
    }));
    await waitFor(() => expect(result.current.issues).toHaveLength(2));

    // Done event clears running and batch progress.
    rerender({
      events: [
        ...initialEvents,
        ev({ seq: 2, kind: 'proofread-started', name: 'qwen2.5:7b' }),
        ev({ seq: 3, kind: 'proofread-batch', chunk: 1, chunks: 3, skipped: 2, count: 1, total: 2 }),
        ev({ seq: 4, kind: 'proofread-done', chunks: 3, count: 1, total: 2 }),
      ],
    });
    await waitFor(() => expect(result.current.running).toBe(false));
    expect(result.current.batch).toBeNull();

    // Dismiss persists via API and removes from local state.
    let dismissed = false;
    await act(async () => {
      dismissed = await result.current.dismiss(i1);
    });
    expect(dismissed).toBe(true);
    expect(result.current.issues).toEqual([i2]);

    // Local helpers remove accepted issues or dictionary words.
    act(() => result.current.removeDictWord('sắc xuất'));
    expect(result.current.issues).toEqual([]);
  });

  it('sets unconfiguredHint when LLM is not configured (local or backend code)', async () => {
    const fetchMock = vi.mocked(fetch);
    fetchMock.mockImplementation(async (_url, init) => {
      if ((init?.method ?? 'GET') === 'GET') {
        return jsonResponse({ chapterId: 'c1', model: '', configured: false, running: false, issues: [] });
      }
      return jsonResponse({ error: 'configure llmUrl and llmModel', code: 'llm_not_configured' }, 400);
    });

    const { result } = renderHook(() => useProofread({ bookId: 'b1', chapterId: 'c1', events: [] }));
    await waitFor(() => expect(result.current.configured).toBe(false));

    let started = true;
    await act(async () => {
      started = await result.current.start();
    });
    expect(started).toBe(false);
    expect(result.current.unconfiguredHint).toBe(true);
    expect(fetchMock).toHaveBeenCalledTimes(1); // did not even POST when known unconfigured

    act(() => result.current.clearHint());
    expect(result.current.unconfiguredHint).toBe(false);
  });

  it('handles cancel, 409 conflict, backend llm_not_configured, and SSE failed/cancelled events', async () => {
    const fetchMock = vi.mocked(fetch);
    let postCall = 0;
    fetchMock.mockImplementation(async (_url, init) => {
      const method = init?.method ?? 'GET';
      if (method === 'GET') {
        return jsonResponse({ chapterId: 'c1', model: 'm1', configured: true, running: true, issues: [llmIssue()] });
      }
      if (method === 'DELETE') {
        return jsonResponse({ cancelled: true });
      }
      if (method === 'POST') {
        postCall += 1;
        if (postCall === 1) return jsonResponse({ error: 'already running' }, 409);
        return jsonResponse({ error: 'not configured', code: 'llm_not_configured' }, 400);
      }
      throw new Error(`Unexpected ${method}`);
    });

    const events: ConsoleEntry[] = [
      ev({ seq: 1, kind: 'proofread-started', name: 'm1' }),
      ev({ seq: 2, kind: 'proofread-batch', chunk: 2, chunks: 5, skipped: 1, count: 0, total: 1 }),
    ];
    const { result, rerender } = renderHook(
      ({ evs }) => useProofread({ bookId: 'b1', chapterId: 'c1', events: evs }),
      { initialProps: { evs: events } }
    );

    await waitFor(() => expect(result.current.running).toBe(true));
    // Seeds batch progress from live events while running.
    expect(result.current.batch).toEqual({
      current: 2,
      total: 5,
      cachedParagraphs: 1,
      newIssues: 0,
      totalIssues: 1,
    });

    await act(async () => {
      await result.current.cancel();
    });
    expect(result.current.running).toBe(false);
    expect(result.current.batch).toBeNull();

    // 409 sets running true.
    await act(async () => {
      expect(await result.current.start()).toBe(false);
    });
    expect(result.current.running).toBe(true);

    // SSE failed surfaces error.
    rerender({ evs: [...events, ev({ seq: 3, kind: 'proofread-failed', level: 'error', state: 'failed', error: 'timeout' })] });
    await waitFor(() => expect(result.current.error).toBe('timeout'));
    expect(result.current.running).toBe(false);

    // Backend llm_not_configured sets hint.
    await act(async () => {
      expect(await result.current.start()).toBe(false);
    });
    expect(result.current.unconfiguredHint).toBe(true);
    expect(result.current.configured).toBe(false);

    // removeIssueById works locally.
    act(() => result.current.removeIssueById('p1:0'));
    expect(result.current.issues).toEqual([]);
  });

  it('handles SSE proofread-cancelled and ignores events from other chapters', async () => {
    vi.mocked(fetch).mockResolvedValue(
      jsonResponse({ chapterId: 'c1', model: 'm1', configured: true, running: true, issues: [] })
    );
    const { result, rerender } = renderHook(
      ({ evs }) => useProofread({ bookId: 'b1', chapterId: 'c1', events: evs }),
      { initialProps: { evs: [] as ConsoleEntry[] } }
    );
    await waitFor(() => expect(result.current.running).toBe(true));

    rerender({
      evs: [
        ev({ seq: 1, chapterId: 'other', kind: 'proofread-done' }),
        ev({ seq: 2, chapterId: 'c1', kind: 'proofread-cancelled', state: 'cancelled' }),
      ],
    });
    await waitFor(() => expect(result.current.running).toBe(false));
  });

  it('surfaces error when dismiss fails and handles empty chapterId', async () => {
    vi.mocked(fetch).mockImplementation(async (_url, init) => {
      if ((init?.method ?? 'GET') === 'GET') {
        return jsonResponse({ chapterId: 'c1', model: 'm1', configured: true, running: false, issues: [llmIssue()] });
      }
      return jsonResponse({ error: 'cached issue not found' }, 404);
    });

    const empty = renderHook(() => useProofread({ bookId: 'b1', chapterId: '', events: [] }));
    expect(empty.result.current.loading).toBe(false);
    expect(await empty.result.current.start()).toBe(false);

    const { result } = renderHook(() => useProofread({ bookId: 'b1', chapterId: 'c1', events: [] }));
    await waitFor(() => expect(result.current.issues).toHaveLength(1));

    await act(async () => {
      expect(await result.current.dismiss(llmIssue())).toBe(false);
    });
    expect(result.current.error).toBe('cached issue not found');
    expect(result.current.issues).toHaveLength(1);
  });
});

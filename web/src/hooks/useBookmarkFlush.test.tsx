import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import { changeBookmark, resetBookmarks } from '../lib/bookmarks';
import { routeFetch } from '../test/helpers';
import { useBookmarkFlush } from './useBookmarkFlush';

const mark = { chapterId: 'c1', sentenceId: 'x-1', sentenceIndex: 1, start: 0, text: 'one', createdAt: '2026-12-02T00:00:00.000Z' };
let visibility: DocumentVisibilityState = 'visible';

beforeEach(() => {
  localStorage.clear();
  resetBookmarks();
  visibility = 'visible';
  vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility);
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('useBookmarkFlush', () => {
  it('sends what waits on start, when online again and when the app is seen again', async () => {
    const fetchMock = routeFetch({ 'POST /api/bookmarks/b1': { bookmarks: [] } });
    const queue = () => changeBookmark('b1', true, mark);
    queue();
    const { rerender, unmount } = renderHook((open: boolean) => useBookmarkFlush(open), { initialProps: false });
    await act(async () => {});
    expect(fetchMock).not.toHaveBeenCalled(); // nobody is signed in
    rerender(true);
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1));
    queue();
    window.dispatchEvent(new Event('online'));
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
    queue();
    visibility = 'hidden';
    document.dispatchEvent(new Event('visibilitychange'));
    await act(async () => {});
    expect(fetchMock).toHaveBeenCalledTimes(2);
    visibility = 'visible';
    document.dispatchEvent(new Event('visibilitychange'));
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(3));
    unmount();
    queue();
    window.dispatchEvent(new Event('online'));
    await act(async () => {});
    expect(fetchMock).toHaveBeenCalledTimes(3);
  });
});

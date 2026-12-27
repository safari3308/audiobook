import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Bookmark } from '../api/bookmarks';
import { routeFetch } from '../test/helpers';
import { bookmarkId, changeBookmark, flushBookmarks, MAX_PER_BOOK, takeRefusal, onBookmarksRefused, resetBookmarks, SEND_MAX, shownBookmarks, subscribeBookmarks, syncBookmarks } from './bookmarks';
import { clearLocalProgress, rememberListener } from './progress';

const URL = '/api/bookmarks/b1';
const mark = (text: string, createdAt = '2026-12-02T00:00:00.000Z'): Bookmark => ({ chapterId: 'c1', sentenceId: 'x-1', sentenceIndex: 1, start: 0, text, createdAt });
const texts = () => shownBookmarks('b1').map((b) => b.text);
const offline = () => {
  throw new TypeError('offline');
};
const sent = (init?: RequestInit) => JSON.parse(String(init?.body)) as { add: Bookmark[]; remove: Bookmark[] };

/** A server that keeps what it is sent, the earlier time of the same Bookmark. */
function server(held: Bookmark[] = []) {
  const store = new Map(held.map((b) => [bookmarkId(b), b]));
  const fetchMock = routeFetch({
    [URL]: () => ({ bookmarks: [...store.values()] }),
    [`POST ${URL}`]: (init?: RequestInit) => {
      const { add, remove } = sent(init);
      remove.forEach((k) => store.delete(bookmarkId(k)));
      add.forEach((b) => store.has(bookmarkId(b)) || store.set(bookmarkId(b), b));
      return { bookmarks: [...store.values()] };
    },
  });
  return { store, fetchMock };
}
const posts = (fetchMock: ReturnType<typeof routeFetch>) => fetchMock.mock.calls.filter(([, i]) => i?.method === 'POST').map(([, i]) => sent(i));

beforeEach(() => {
  localStorage.clear();
  resetBookmarks();
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('Bookmarks on the device', () => {
  it('keeps an addition made offline and sends it once later', async () => {
    routeFetch({ [`POST ${URL}`]: offline });
    expect(changeBookmark('b1', true, mark('one'))).toBe('kept');
    await syncBookmarks('b1', false);
    expect(texts()).toEqual(['one']);

    const { fetchMock, store } = server();
    await syncBookmarks('b1', true);
    await syncBookmarks('b1', true);
    expect(posts(fetchMock)).toEqual([{ add: [mark('one')], remove: [] }]);
    expect(store.size).toBe(1);
    expect(texts()).toEqual(['one']);
  });

  it('sends only the newest change of one Bookmark', async () => {
    const { fetchMock } = server();
    changeBookmark('b1', true, mark('one'));
    changeBookmark('b1', false, mark('one'));
    expect(texts()).toEqual([]);
    await syncBookmarks('b1', false);
    expect(posts(fetchMock)).toEqual([{ add: [], remove: [{ chapterId: 'c1', sentenceId: 'x-1', start: 0, text: 'one' }] }]);
  });

  it('shows the same selection from two devices once, with the first time', async () => {
    const first = mark('one', '2026-12-01T00:00:00.000Z');
    const { store } = server([first]);
    changeBookmark('b1', true, mark('one'));
    expect(texts()).toEqual(['one']);
    await syncBookmarks('b1', true);
    expect(store.size).toBe(1);
    expect(shownBookmarks('b1')).toEqual([first]);
  });

  it('loads the list, and keeps the last one when the server cannot be reached', async () => {
    server([mark('one')]);
    await syncBookmarks('b1', true);
    expect(texts()).toEqual(['one']);
    expect(shownBookmarks('b1')).toBe(shownBookmarks('b1'));
    routeFetch({ [URL]: offline });
    await syncBookmarks('b1', true);
    routeFetch({ [URL]: 500 });
    await syncBookmarks('b1', true);
    expect(texts()).toEqual(['one']);
  });

  it.each([500, 429, 401, 403])('keeps the queue after a %i', async (status) => {
    routeFetch({ [`POST ${URL}`]: status });
    changeBookmark('b1', true, mark('one'));
    await syncBookmarks('b1', false);
    const { fetchMock } = server();
    await syncBookmarks('b1', false);
    expect(posts(fetchMock)).toHaveLength(1);
  });

  it('drops a change the server will never take, and goes on', async () => {
    const { fetchMock } = server();
    routeFetch({ [`POST ${URL}`]: 400 });
    changeBookmark('b1', true, mark('one'));
    await syncBookmarks('b1', false);
    expect(texts()).toEqual([]);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('sends a long queue in parts', async () => {
    const { fetchMock } = server();
    for (let i = 0; i < SEND_MAX + 2; i++) changeBookmark('b1', true, mark(`w${i}`));
    await syncBookmarks('b1', false);
    expect(posts(fetchMock).map((p) => p.add.length)).toEqual([SEND_MAX, 2]);
    expect(texts()).toHaveLength(SEND_MAX + 2);
  });

  it('keeps a change made while its Bookmark was being sent', async () => {
    const { fetchMock, store } = server();
    let answer = () => {};
    routeFetch({ [`POST ${URL}`]: () => new Promise((resolve) => (answer = () => resolve({ bookmarks: [mark('one')] }))) });
    changeBookmark('b1', true, mark('one'));
    const sending = syncBookmarks('b1', false);
    await vi.waitFor(() => expect(fetch).toHaveBeenCalled());
    changeBookmark('b1', false, mark('one'));
    vi.stubGlobal('fetch', fetchMock);
    answer();
    await sending;
    expect(posts(fetchMock)).toHaveLength(1);
    expect(store.size).toBe(0);
    expect(texts()).toEqual([]);
  });

  it('keeps one request per Book at a time', async () => {
    let running = 0;
    let most = 0;
    routeFetch({
      [URL]: async () => {
        most = Math.max(most, ++running);
        await Promise.resolve();
        running--;
        return { bookmarks: [] };
      },
    });
    await Promise.all([syncBookmarks('b1', true), syncBookmarks('b1', true)]);
    expect(most).toBe(1);
  });

  const forgettings: [string, () => void][] = [
    ['sign-out', clearLocalProgress],
    ['another Listener', () => rememberListener('two')],
    // Another tab of this browser signed out: only the storage tells.
    ['sign-out in another tab', () => localStorage.setItem('audiobook.cleared', '99')],
  ];
  const lateAnswers = forgettings.flatMap(([name, forget]) => [
    ['the list', name, 'GET', forget] as const,
    ['a send', name, 'POST', forget] as const,
  ]);
  it.each(lateAnswers)('leaves nothing of the answer to %s that arrives after %s', async (_, __, method, forget) => {
    rememberListener('one');
    let answer = () => {};
    routeFetch({ [`${method} ${URL}`]: () => new Promise((resolve) => (answer = () => resolve({ bookmarks: [mark('private')] }))) });
    if (method === 'POST') changeBookmark('b1', true, mark('private'));
    const sending = syncBookmarks('b1', method === 'GET');
    await vi.waitFor(() => expect(fetch).toHaveBeenCalled());
    forget();
    answer();
    await sending;
    expect(localStorage.getItem('audiobook.bookmarks.b1')).toBeNull();
  });

  it('clears the list and the queue on sign-out, and sends nothing after it', async () => {
    const { fetchMock } = server([mark('one')]);
    await syncBookmarks('b1', true);
    changeBookmark('b1', true, mark('two'));
    const sending = syncBookmarks('b1', false);
    clearLocalProgress();
    await sending;
    expect(texts()).toEqual([]);
    expect(Object.keys(localStorage).filter((k) => k.startsWith('audiobook.bookmark'))).toEqual([]);
    expect(posts(fetchMock)).toEqual([]);
  });

  it('refuses one over the limit of a Book, and tells when the server does', async () => {
    const many = Array.from({ length: MAX_PER_BOOK }, (_, i) => mark(`w${i}`));
    server(many);
    await syncBookmarks('b1', true);
    expect(changeBookmark('b1', true, mark('over'))).toBe('full');
    expect(changeBookmark('b1', true, mark('w1'))).toBe('kept');

    const told = vi.fn();
    const undo = onBookmarksRefused(told);
    routeFetch({ [`POST ${URL}`]: { bookmarks: [], refused: [mark('w1')] } });
    await syncBookmarks('b1', false);
    expect(told).toHaveBeenCalled();
    expect(takeRefusal('b1')).toBe(true);
    undo();
  });

  it('says when the device cannot keep a change', () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new DOMException('full', 'QuotaExceededError');
    });
    expect(changeBookmark('b1', true, mark('one'))).toBe('failed');
  });

  it('tells its readers, also of another tab, and survives what it cannot read', () => {
    const heard = vi.fn();
    const undo = subscribeBookmarks(heard);
    changeBookmark('b1', true, mark('one'));
    window.dispatchEvent(new StorageEvent('storage'));
    expect(heard).toHaveBeenCalledTimes(2);
    undo();
    window.dispatchEvent(new StorageEvent('storage'));
    expect(heard).toHaveBeenCalledTimes(2);
    localStorage.setItem('audiobook.bookmarks.b1', 'nonsense');
    localStorage.setItem('audiobook.bookmarkQueue.b1', 'null');
    expect(texts()).toEqual([]);
  });

  it('sends what waits in every Book', async () => {
    const fetchMock = routeFetch({ 'POST /api/bookmarks/b1': { bookmarks: [] }, 'POST /api/bookmarks/b2': { bookmarks: [] } });
    changeBookmark('b1', true, mark('one'));
    changeBookmark('b2', true, mark('two'));
    await flushBookmarks();
    expect(fetchMock.mock.calls.map(([url, i]) => [String(url), i?.method]).sort()).toEqual([
      ['/api/bookmarks/b1', 'POST'],
      ['/api/bookmarks/b2', 'POST'],
    ]);
  });

  it('does not send again what the server took when the list cannot be written', async () => {
    const { fetchMock } = server();
    changeBookmark('b1', true, mark('one'));
    const real = Storage.prototype.setItem;
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(function (this: Storage, key: string, value: string) {
      if (key === 'audiobook.bookmarks.b1') throw new DOMException('full', 'QuotaExceededError');
      real.call(this, key, value);
    });
    await syncBookmarks('b1', false);
    await syncBookmarks('b1', false);
    expect(posts(fetchMock)).toHaveLength(1);
    expect(localStorage.getItem('audiobook.bookmarkQueue.b1')).toBeNull();
  });

  it('resends one by one after a 400, so only the bad change is lost', async () => {
    const taken: string[] = [];
    routeFetch({
      [`POST ${URL}`]: (init?: RequestInit) => {
        const { add } = sent(init);
        if (add.some((b) => b.text === 'bad')) return new Response('{}', { status: 400 });
        taken.push(...add.map((b) => b.text));
        return { bookmarks: [] };
      },
    });
    for (const text of ['one', 'bad', 'two']) changeBookmark('b1', true, mark(text));
    await syncBookmarks('b1', false);
    expect(taken).toEqual(['one', 'two']);
    expect(localStorage.getItem('audiobook.bookmarkQueue.b1')).toBeNull();
  });

  it('does not put a slow list over a newer one of another tab', async () => {
    let answer = () => {};
    routeFetch({ [URL]: () => new Promise((resolve) => (answer = () => resolve({ bookmarks: [] }))) });
    const loading = syncBookmarks('b1', true);
    await vi.waitFor(() => expect(fetch).toHaveBeenCalled());
    localStorage.setItem('audiobook.bookmarks.b1', JSON.stringify([mark('newer')]));
    answer();
    await loading;
    expect(texts()).toEqual(['newer']);
  });

  it('remembers a refusal until it is told, and not for the next Listener', async () => {
    routeFetch({ [`POST ${URL}`]: { bookmarks: [], refused: [mark('one')] } });
    changeBookmark('b1', true, mark('one'));
    await syncBookmarks('b1', false);
    expect([takeRefusal('b1'), takeRefusal('b1')]).toEqual([true, false]);
    changeBookmark('b1', true, mark('one'));
    await syncBookmarks('b1', false);
    clearLocalProgress();
    expect(takeRefusal('b1')).toBe(false);
  });

  it('clears everything of a Listener also when the storage is full', () => {
    rememberListener('one');
    changeBookmark('b1', true, mark('private'));
    localStorage.setItem('audiobook.last', '{}');
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new DOMException('full', 'QuotaExceededError');
    });
    expect(() => rememberListener('two')).not.toThrow();
    expect(Object.keys(localStorage).filter((k) => k !== 'audiobook.cleared')).toEqual(['audiobook.listener']);
  });
});

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Route, Routes } from 'react-router-dom';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { Bookmark } from '../api/bookmarks';
import { BottomStack } from '../components/BottomStack';
import { ListeningSession } from '../components/ListeningSession';
import { PlayerDock } from '../components/PlayerDock';
import { activateLocale } from '../i18n';
import { resetBookmarks } from '../lib/bookmarks';
import { resetListeningAudio } from '../lib/listeningAudio';
import { listeningState, resetListening } from '../lib/listeningSession';
import { resetSaves } from '../lib/progress';
import { STATUS_MS } from '../hooks/useStatus';
import { FakeAudio } from '../test/fakeAudio';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { clearSelection, selectText } from '../test/selectText';
import { ListenBookPage } from './ListenBookPage';
import { ListenPage } from './ListenPage';

// Each Sentence has formatting, so each one that is drawn asks for its text once.
const drawn = vi.hoisted(() => ({ n: 0 }));
vi.mock('../components/MarkedText', async (original) => {
  const real = await original<typeof import('../components/MarkedText')>();
  return {
    ...real,
    between: (...args: Parameters<typeof real.between>) => {
      drawn.n++;
      return real.between(...args);
    },
  };
});

const marks = [{ t: 'b', s: 0, e: 1 }];
const part = (c: string) => ({ index: 1, audio: `audio/${c}.m4a`, timing: `timing/${c}.json`, durationSeconds: 40, size: 1, firstSentence: '', lastSentence: '' });
const book = {
  id: 'b1', title: 'Book', author: 'A', language: 'en', voice: 'v', publishedAt: '', durationSeconds: 80,
  chapters: [
    { id: 'c1', title: 'One', durationSeconds: 40, parts: [part('c1')] },
    { id: 'c2', title: 'Two', durationSeconds: 40, parts: [part('c2')] },
  ],
};
const file = (p: string) => `/api/library/books/b1/files/${p}`;
const chapter = (c: string, ids: string[], words: string[]) => ({
  [file(`chapters/${c}.json`)]: { id: c, paragraphs: [{ kind: 'text', sentences: ids.map((id, i) => ({ id, text: words[i], marks })) }] },
  [file(`timing/${c}.json`)]: { part: 1, durationSeconds: 40, sentences: ids.map((id, i) => ({ id, start: i * 10, end: (i + 1) * 10 })) },
});

const bookmark = (chapterId: string, sentenceId: string, sentenceIndex: number, text: string): Bookmark => ({
  chapterId, sentenceId, sentenceIndex, start: 0, text, createdAt: '2026-12-02T10:00:00.000Z',
});
const third = bookmark('c1', 'ccc-2', 2, 'Third one.');
// Its Sentence has moved: text was added before it since it was marked.
const other = bookmark('c2', 'eee-0', 0, 'Other two.');
const gone = bookmark('c9', 'zzz-0', 0, 'Lost words.');

let held: Bookmark[] = [];
let posted: { add: Bookmark[]; remove: Bookmark[] }[] = [];

function serve() {
  return routeFetch({
    '/api/library/books/b1': book,
    ...chapter('c1', ['aaa-0', 'bbb-1', 'ccc-2'], ['First one.', 'Second one.', 'Third one.']),
    ...chapter('c2', ['ddd-0', 'eee-1'], ['Other one.', 'Other two.']),
    '/api/bookmarks/b1': () => ({ bookmarks: held }),
    'POST /api/bookmarks/b1': (init?: RequestInit) => {
      const change = JSON.parse(String(init?.body)) as (typeof posted)[number];
      posted.push(change);
      held = [...held.filter((b) => !change.remove.some((r) => r.sentenceId === b.sentenceId && r.text === b.text)), ...change.add];
      return { bookmarks: held };
    },
  });
}

beforeEach(() => {
  localStorage.clear();
  activateLocale('en');
  held = [];
  posted = [];
  FakeAudio.instances = [];
  resetListening();
  resetListeningAudio();
  resetSaves();
  resetBookmarks();
  vi.stubGlobal('Audio', FakeAudio);
  vi.stubGlobal('caches', undefined);
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(() => {
  clearSelection();
  vi.unstubAllGlobals();
});

const sentence = (id: string) => document.getElementById(`s-${id}`)!;
const tick = (t: number) => act(() => FakeAudio.last.tick(t));
const sign = (id: string) => within(sentence(id)).queryByRole('img', { name: 'Bookmarked' });
const scrolled = () => vi.mocked(Element.prototype.scrollIntoView).mock.instances.map((e) => (e as unknown as Element).id);
const saves = (fetchMock: ReturnType<typeof serve>) => fetchMock.mock.calls.filter(([, i]) => i?.method === 'PUT');
const press = async (name: string | RegExp) => userEvent.click(await screen.findByRole('button', { name }));
const sheet = () => screen.getByRole('dialog', { name: 'Bookmarks' });
const entry = (words: string) => within(sheet()).getByText(words).closest('li')!;

async function open(route = '/books/b1/chapters/c1') {
  const fetchMock = serve();
  renderWithProviders(
    <>
      <Routes>
        <Route path="books/:id" element={<ListenBookPage />} />
        <Route path="books/:id/chapters/:cid" element={<ListenPage />} />
      </Routes>
      <ListeningSession />
      <BottomStack navigation={null}>
        <PlayerDock />
      </BottomStack>
    </>,
    route
  );
  if (route.includes('chapters')) await screen.findByText((_, el) => el?.id === (route.endsWith('c2') ? 's-ddd-0' : 's-aaa-0'));
  else await screen.findByRole('button', { name: 'Bookmarks' });
  return fetchMock;
}

async function playing() {
  const fetchMock = await open();
  await press('Play');
  tick(1);
  await waitFor(() => expect(sentence('aaa-0').dataset.active).toBe('true'));
  return fetchMock;
}

describe('bookmarking a selection', () => {
  it('keeps it, shows the sign, and offers to remove exactly that selection', async () => {
    await open();
    selectText(sentence('bbb-1'), 0, sentence('bbb-1'), 6);
    drawn.n = 0;
    await press('Bookmark');
    expect(screen.getByText('Bookmarked')).toBeTruthy();
    expect(sign('bbb-1')).toBeTruthy();
    expect(drawn.n).toBe(1);
    await waitFor(() => expect(posted).toHaveLength(1));
    expect(posted[0].add[0]).toMatchObject({ chapterId: 'c1', sentenceId: 'bbb-1', sentenceIndex: 1, start: 0, text: 'Second' });

    // Other words of the same Sentence are another Bookmark.
    selectText(sentence('bbb-1'));
    expect(await screen.findByRole('button', { name: 'Bookmark' })).toBeTruthy();
    selectText(sentence('bbb-1'), 0, sentence('bbb-1'), 6);
    drawn.n = 0;
    await press('Remove bookmark');
    expect(screen.getByText('Bookmark removed')).toBeTruthy();
    expect(sign('bbb-1')).toBeNull();
    expect(drawn.n).toBe(1);
    await waitFor(() => expect(posted[1]?.remove).toHaveLength(1));
  });

  it('counts positions as before in a Sentence with the sign', async () => {
    held = [bookmark('c1', 'bbb-1', 1, 'Second')];
    await open();
    await waitFor(() => expect(sign('bbb-1')).toBeTruthy());
    selectText(sentence('bbb-1'), 7, sentence('bbb-1'), 10);
    await press('Bookmark');
    await waitFor(() => expect(posted[0]?.add[0]).toMatchObject({ start: 7, text: 'one' }));
  });

  it('removes the one whose Sentence has moved', async () => {
    held = [other];
    await open('/books/b1/chapters/c2');
    await screen.findByText((_, el) => el?.id === 's-eee-1');
    await waitFor(() => expect(sign('eee-1')).toBeTruthy());
    selectText(sentence('eee-1'));
    await press('Remove bookmark');
    await waitFor(() => expect(posted[0]?.remove).toEqual([{ chapterId: 'c2', sentenceId: 'eee-0', start: 0, text: 'Other two.' }]));
  });

  it('says when the Book is full', async () => {
    held = Array.from({ length: 500 }, (_, i) => bookmark('c2', 'ddd-0', 0, `w${i}`));
    await open();
    await waitFor(() => expect(localStorage.getItem('audiobook.bookmarks.b1')).not.toBeNull());
    selectText(sentence('bbb-1'));
    await press('Bookmark');
    expect(screen.getByText('This book has 500 bookmarks. Remove one to add another.')).toBeTruthy();
    expect(posted).toEqual([]);
  });
});

describe('what is said about a Bookmark', () => {
  it('tells when the server had no room, and goes away again', async () => {
    const fetchMock = await open();
    const inner = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation(async (input, init) =>
      init?.method === 'POST' && String(input) === '/api/bookmarks/b1'
        ? new Response(JSON.stringify({ bookmarks: [], refused: [third] }))
        : inner(input, init)
    );
    vi.useFakeTimers({ shouldAdvanceTime: true });
    selectText(sentence('bbb-1'));
    await press('Bookmark');
    expect(await screen.findByText('This book has 500 bookmarks. Remove one to add another.')).toBeTruthy();
    await act(() => vi.advanceTimersByTimeAsync(STATUS_MS));
    expect(screen.queryByText(/This book has 500/)).toBeNull();
    vi.useRealTimers();
  });

  it('asks about another device before listening from the Book page', async () => {
    held = [third];
    const place = { chapterId: 'c1', part: 1, offset: 5, sentenceId: 'aaa-0', sentenceIndex: 0 };
    const theirs = { bookId: 'b1', revision: 9, device: 'other', stopped: place, interaction: place, updatedAt: '2026-12-01T00:00:00Z' };
    const fetchMock = await playing();
    const inner = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation(async (input, init) =>
      init?.method === 'PUT' ? new Response(JSON.stringify({ current: theirs }), { status: 409 }) : inner(input, init)
    );
    await press('Pause'); // the save meets the other device's place
    await screen.findByRole('button', { name: 'Keep my place' });
    await userEvent.click(screen.getByRole('link', { name: '← Chapters' }));
    await press('Bookmarks');
    await userEvent.click(within(sheet()).getByRole('button', { name: 'Listen from here' }));
    await screen.findByText((_, el) => el?.id === 's-ccc-2');
    expect(FakeAudio.last.paused).toBe(true);
    expect(FakeAudio.last.currentTime).toBe(1);
  });
});

describe('the list on the listening page', () => {
  it('scrolls within the Chapter that is being listened to, and the audio goes on', async () => {
    held = [third];
    const fetchMock = await playing();
    const before = saves(fetchMock).length;
    await press('Bookmarks');
    await userEvent.click(within(entry('Third one.')).getByRole('button', { name: /^One/ }));
    expect(screen.queryByRole('dialog')).toBeNull();
    await waitFor(() => expect(document.activeElement).toBe(sentence('ccc-2')));
    expect(scrolled().at(-1)).toBe('s-ccc-2');
    expect(listeningState().following).toBe(false);
    expect(FakeAudio.last.paused).toBe(false);
    expect(FakeAudio.last.currentTime).toBe(1);
    expect(saves(fetchMock)).toHaveLength(before);
  });

  it('opens another Chapter silent at the Sentence, saving nothing there, and still offers the saved place', async () => {
    held = [other];
    const place = { chapterId: 'c2', part: 1, offset: 5, sentenceId: 'ddd-0', sentenceIndex: 0 };
    const fetchMock = await open();
    const inner = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation(async (input, init) =>
      String(input) === '/api/progress/b1' && !init?.method
        ? new Response(JSON.stringify({ bookId: 'b1', revision: 3, device: 'x', stopped: place, interaction: place, updatedAt: '2026-12-01T00:00:00Z' }))
        : inner(input, init)
    );
    await press('Bookmarks');
    await userEvent.click(within(entry('Other two.')).getByRole('button', { name: /^Two/ }));
    await waitFor(() => expect(document.activeElement?.id).toBe('s-eee-1'));
    expect(await screen.findByRole('region', { name: 'Resume' })).toBeTruthy();
    expect(listeningState().session?.chapter.id).toBe('c2');
    expect(listeningState().following).toBe(false);
    expect(FakeAudio.instances.every((a) => a.paused)).toBe(true);
    expect(FakeAudio.last.currentTime).toBe(0);
    expect(saves(fetchMock)).toEqual([]);
  });

  it('listens from a Bookmark of this Chapter within the tap', async () => {
    held = [third];
    await open();
    await press('Bookmarks');
    const button = within(entry('Third one.')).getByRole('button', { name: 'Listen from here' });
    const play = vi.spyOn(FakeAudio.last, 'play');
    act(() => button.click());
    expect(play).toHaveBeenCalledTimes(1);
    expect(FakeAudio.last.currentTime).toBe(20);
  });

  it('listens from a Bookmark of another Chapter, found by its words, and saves that place', async () => {
    held = [other];
    const fetchMock = await playing();
    await press('Bookmarks');
    await userEvent.click(within(entry('Other two.')).getByRole('button', { name: 'Listen from here' }));
    await waitFor(() => expect(FakeAudio.last.currentTime).toBe(10));
    expect(FakeAudio.last.paused).toBe(false);
    await waitFor(() => expect(saves(fetchMock).some(([, i]) => String(i?.body).includes('"sentenceId":"eee-1"'))).toBe(true));
  });

  it('removes with Undo, and keeps a Bookmark whose Chapter is gone', async () => {
    held = [gone, third];
    await open();
    await press('Bookmarks');
    expect(within(entry('Lost words.')).getByText('Chapter not found')).toBeTruthy();
    expect(within(entry('Lost words.')).getAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual(['Remove bookmark']);

    await userEvent.click(within(entry('Third one.')).getByRole('button', { name: 'Remove bookmark' }));
    const undo = within(sheet()).getByRole('button', { name: 'Undo' });
    expect(document.activeElement).toBe(undo);
    expect(sign('ccc-2')).toBeNull();
    await userEvent.click(undo);
    expect(sign('ccc-2')).toBeTruthy();
    await waitFor(() => expect(held.map((b) => b.text).sort()).toEqual(['Lost words.', 'Third one.']));
    expect(held.find((b) => b.text === 'Third one.')?.createdAt).toBe(third.createdAt);

    // Closing forgets what could be taken back.
    await userEvent.click(within(entry('Third one.')).getByRole('button', { name: 'Remove bookmark' }));
    await userEvent.click(screen.getByRole('button', { name: 'Close the bookmarks' }));
    await press('Bookmarks');
    expect(within(sheet()).queryByRole('button', { name: 'Undo' })).toBeNull();
  });

  it('says when there is none, and closes with Escape', async () => {
    await open();
    await press('Bookmarks');
    expect(within(sheet()).getByText(/No bookmarks yet/)).toBeTruthy();
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Bookmarks' }));
  });
});

describe('the list on the Book page', () => {
  it('opens the Chapter at the Sentence without playing', async () => {
    held = [third];
    const fetchMock = await open('/books/b1');
    await press('Bookmarks');
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: /^One/ }));
    await waitFor(() => expect(document.activeElement?.id).toBe('s-ccc-2'));
    expect(FakeAudio.instances.every((a) => a.paused)).toBe(true);
    expect(saves(fetchMock)).toEqual([]);
  });

  it('listens from a Bookmark, and can remove and restore one', async () => {
    held = [third];
    await open('/books/b1');
    await press('Bookmarks');
    await waitFor(() => expect(within(sheet()).getByText('Third one.')).toBeTruthy());
    await userEvent.click(within(sheet()).getByRole('button', { name: 'Remove bookmark' }));
    await userEvent.click(within(sheet()).getByRole('button', { name: 'Undo' }));
    await userEvent.click(within(sheet()).getByRole('button', { name: 'Listen from here' }));
    await waitFor(() => expect(FakeAudio.last.currentTime).toBe(20));
    expect(FakeAudio.last.paused).toBe(false);
  });

  it('goes back to the session on the Chapter of the Bookmark', async () => {
    held = [third];
    await playing();
    await userEvent.click(screen.getByRole('link', { name: '← Chapters' }));
    await press('Bookmarks');
    await userEvent.click(within(sheet()).getByRole('button', { name: 'Listen from here' }));
    await screen.findByText((_, el) => el?.id === 's-ccc-2');
    expect(FakeAudio.last.currentTime).toBe(20);
  });
});

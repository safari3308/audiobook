import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, renderHook, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { I18nProvider } from '@lingui/react';
import { i18n } from '@lingui/core';
import type { PublishedManifest } from '../api/library';
import type { Place } from '../api/progress';
import { HostingRoot } from '../components/HostingRoot';
import { HostingShell } from '../components/HostingShell';
import { PLACE_WAIT_MS } from '../hooks/useBookPlace';
import { resetPlaybackTimers } from '../hooks/usePlaybackTimers';
import { useProgress } from '../hooks/useProgress';
import { listeningState } from '../lib/listeningSession';
import { clearLocalProgress, deviceLabel, readPending, readRevision, savePlace, writeRevision } from '../lib/progress';
import { readSpot, writeSpot } from '../lib/spot';
import { FakeAudio } from '../test/fakeAudio';
import { routeFetch } from '../test/helpers';
import { ListenBookPage } from './ListenBookPage';
import { ListenPage } from './ListenPage';
import { ReadingPage } from './ReadingPage';

const chapter = (id: string, title: string) => ({
  id,
  title,
  durationSeconds: 900,
  parts: [{ index: 1, audio: `audio/${id}-1.m4a`, timing: `timing/${id}-1.json`, durationSeconds: 900, size: 1, firstSentence: '', lastSentence: '' }],
});
const book = {
  id: 'b1', title: 'Book', author: 'A', language: 'en', voice: 'v', publishedAt: '', durationSeconds: 2700,
  chapters: [chapter('c1', 'One'), chapter('c2', 'Two'), chapter('c3', 'Three')],
} as PublishedManifest;

const at = (chapterId: string, offset: number): Place => ({ chapterId, part: 1, offset, sentenceIndex: 0 });
const located = (number: number, seconds: number) => ({
  chapterTitle: ['One', 'Two', 'Three'][number - 1], chapterNumber: number, chapterSeconds: seconds,
  bookSeconds: (number - 1) * 900 + seconds, chapterDurationSeconds: 900,
});

interface Body {
  revision: number;
  device: string;
  stopped?: Place;
  interaction?: Place;
}
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
/** A promise that the test answers by hand. */
function gate() {
  let open = () => {};
  const wait = new Promise<void>((resolve) => (open = resolve));
  return { wait, open: () => act(async () => open()) };
}

/** Hosting's Progress for one Book: a save with any other revision than the stored one is refused. */
function hosting(revision: number, place?: Place) {
  const it = {
    record: place ? { bookId: 'b1', revision, device: 'phone 1', stopped: place, interaction: place, updatedAt: '2026-12-20T10:00:00Z' } : null,
    accepted: [] as Body[],
    refused: [] as Body[],
    /** How GET of the record answers: at once, with an error, or when the test says so. */
    get: 'ok' as 'ok' | 'fail' | Promise<void>,
    text: null as Promise<void> | null,
    put: null as Promise<void> | null,
    list: null as unknown[] | null,
    titles: [{ id: 'b1', title: 'Book' }],
    /** Another device saves. */
    moveTo(next: number, to: Place) {
      it.record = { bookId: 'b1', revision: next, device: 'tablet 1', stopped: to, interaction: to, updatedAt: '2026-12-27T10:00:00Z' };
    },
  };
  const files = Object.fromEntries(
    book.chapters.flatMap(({ id }) => [
      [`/api/library/books/b1/files/chapters/${id}.json`, async () => {
        await it.text;
        return { id, paragraphs: [{ kind: 'text', sentences: [{ id: `${id}-s1`, text: `First of ${id}.` }] }] };
      }],
      [`/api/library/books/b1/files/timing/${id}-1.json`, { part: 1, durationSeconds: 900, sentences: [{ id: `${id}-s1`, start: 0, end: 900 }] }],
    ])
  );
  routeFetch({
    '/api/me': { sub: 'u1', name: 'Ann', email: 'ann@example.com', role: 'basic' },
    '/api/library': () => it.titles,
    '/api/library/books/b1': book,
    ...files,
    '/api/progress': () =>
      it.list ?? (it.record ? [{ ...it.record, book: { durationSeconds: 2700, chapterCount: 3, stopped: located(1, it.record.stopped.offset), interaction: located(1, it.record.stopped.offset) } }] : []),
    'GET /api/progress/b1': async () => {
      if (it.get === 'fail') return 500;
      if (it.get !== 'ok') await it.get;
      return it.record ? json(it.record) : 404;
    },
    'PUT /api/progress/b1': async (init?: RequestInit) => {
      const body = JSON.parse(String(init?.body)) as Body;
      if (body.revision !== (it.record?.revision ?? 0)) {
        it.refused.push(body);
        return json({ error: 'stale', current: it.record }, 409);
      }
      it.accepted.push(body);
      it.record = { bookId: 'b1', updatedAt: '2026-12-27T11:00:00Z', stopped: at('c1', 0), interaction: at('c1', 0), ...it.record, ...body, revision: body.revision + 1 };
      const answer = it.record;
      await it.put;
      return json(answer);
    },
  });
  return it;
}

let path = '';
function Probe() {
  path = useLocation().pathname;
  return null;
}
const app = (entry = '/books/b1') =>
  render(
    <StrictMode>
      <I18nProvider i18n={i18n}>
        <MemoryRouter initialEntries={[entry]}>
          <Routes>
            <Route element={<HostingRoot />}>
              <Route element={<HostingShell />}>
              <Route path="books/:id" element={<ListenBookPage />} />
              <Route path="books/:id/chapters/:cid" element={<ListenPage />} />
              <Route path="reading" element={<ReadingPage />} />
              </Route>
            </Route>
          </Routes>
          <Probe />
        </MemoryRouter>
      </I18nProvider>
    </StrictMode>
  );

const audio = () => FakeAudio.last;
const button = (name: string | RegExp) => screen.findByRole('button', { name });
/** The button, once it can be tapped. */
async function ready(name: string | RegExp) {
  const found = (await button(name)) as HTMLButtonElement;
  await waitFor(() => expect(found.disabled).toBe(false));
  return found;
}
const press = async (name: string | RegExp) => userEvent.click(await ready(name));
const question = () => screen.findByRole('alertdialog');
const settle = () => act(() => new Promise<void>((resolve) => setTimeout(resolve, 20)));
const remember = (place: Place, revision = 4) => {
  localStorage.setItem('audiobook.place.b1', JSON.stringify({ stopped: place, interaction: place }));
  writeRevision('b1', revision);
};

const offline = () => vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL) => {
  if (String(input) === '/api/me') return json({ sub: 'u1', name: 'Ann', email: 'a@b.c', role: 'basic' });
  if (String(input) === '/api/library/books/b1') return json(book);
  throw new TypeError('Failed to fetch');
}));
/** The question is open, nothing sounds, and the other device's place is still the stored one. */
async function asked(server: ReturnType<typeof hosting>, theirs = 9) {
  const dialog = await question();
  expect(dialog.textContent).toContain('tablet 1');
  await settle();
  expect(audio().paused).toBe(true);
  expect(server.accepted).toEqual([]);
  expect(server.record?.revision).toBe(theirs);
  expect(readRevision('b1')).toBeLessThan(theirs);
}

beforeEach(() => {
  FakeAudio.instances = [];
  localStorage.setItem('audiobook.listener', 'u1');
  vi.stubGlobal('Audio', FakeAudio);
  vi.stubGlobal('caches', undefined);
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(() => {
  resetPlaybackTimers();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('a place from another device that the page did not show', () => {
  it('is asked about from an out-of-date Book page', async () => {
    const server = hosting(4, at('c1', 100));
    app();
    const go = await ready('Continue listening');
    server.moveTo(9, at('c3', 300));
    await userEvent.click(go);
    await asked(server);
  });

  it.each(['the text comes after the record', 'the text comes before the record'])('is asked about when %s', async (order) => {
    const server = hosting(4, at('c1', 100));
    app();
    const go = await ready('Continue listening');
    server.moveTo(9, at('c3', 300));
    const held = gate();
    if (order === 'the text comes after the record') server.text = held.wait;
    else server.get = held.wait;
    await userEvent.click(go);
    await settle();
    await held.open();
    await asked(server);
  });

  it('is asked about from an out-of-date Reading tab', async () => {
    const server = hosting(4, at('c1', 100));
    app('/reading');
    const card = await button(/Book/);
    server.moveTo(9, at('c3', 300));
    await userEvent.click(card);
    await asked(server);
  });

  it('is asked about when the Book page could not fetch it', async () => {
    remember(at('c1', 100));
    const server = hosting(4, at('c1', 100));
    server.get = 'fail';
    app();
    const go = await ready('Continue listening');
    server.moveTo(9, at('c3', 300));
    server.get = 'ok';
    await userEvent.click(go);
    await asked(server);
  });

  it('is asked about when the Book page was answered too late', async () => {
    remember(at('c1', 100));
    const server = hosting(4, at('c1', 100));
    server.moveTo(9, at('c3', 300));
    const held = gate();
    server.get = held.wait;
    vi.useFakeTimers({ shouldAdvanceTime: true });
    app();
    await button('Loading…');
    await act(() => vi.advanceTimersByTimeAsync(PLACE_WAIT_MS + 100));
    const go = await ready('Continue listening');
    vi.useRealTimers();
    // Only the page's own request is still waiting; the Chapter page is answered at once.
    server.get = 'ok';
    await userEvent.click(go);
    await asked(server);
    await held.open();
  });

  it.each([
    ['Start listening', at('gone', 1)],
    ['Listen again', at('c3', 898)],
  ])('is asked about after "%s"', async (words, shown) => {
    const server = hosting(4, shown);
    app();
    const go = await ready(words);
    server.moveTo(9, at('c2', 300));
    await userEvent.click(go);
    await asked(server);
  });

  it('is asked about when the player moves to another Chapter', async () => {
    const server = hosting(4, at('c1', 100));
    app('/books/b1/chapters/c1');
    await screen.findByRole('region', { name: 'Resume' });
    server.moveTo(9, at('c3', 300));
    await act(async () => listeningState().view!.actions.next());
    await asked(server);
  });

  it('can be taken with "Jump there"', async () => {
    const server = hosting(4, at('c1', 100));
    app();
    const go = await ready('Continue listening');
    server.moveTo(9, at('c3', 300));
    const text = gate();
    server.text = text.wait;
    await userEvent.click(go);
    await question();
    await userEvent.click(screen.getByRole('button', { name: 'Jump there' }));
    await text.open();
    await waitFor(() => expect(path).toBe('/books/b1/chapters/c3'));
    await waitFor(() => expect(audio().src).toContain('c3-1.m4a'));
    await waitFor(() => expect(audio().currentTime).toBe(300));
    await settle();
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(server.accepted.every((s) => s.stopped?.chapterId === 'c3')).toBe(true);
    expect(server.record?.stopped.chapterId).toBe('c3');
  });

  it('can be turned down with "Keep my place"', async () => {
    const server = hosting(4, at('c1', 100));
    app();
    const go = await ready('Continue listening');
    server.moveTo(9, at('c3', 300));
    await userEvent.click(go);
    await question();
    await waitFor(() => expect(audio().currentTime).toBe(100));
    await userEvent.click(screen.getByRole('button', { name: 'Keep my place' }));
    await waitFor(() => expect(server.accepted.length).toBeGreaterThan(0));
    expect(server.accepted[0]).toMatchObject({ revision: 9, interaction: { chapterId: 'c1', offset: 100 } });
  });

  it('is not invented from a save of this device that is still on its way', async () => {
    const server = hosting(4, at('c1', 100));
    app();
    const go = await ready('Continue listening');
    const saved = gate();
    server.put = saved.wait;
    const record = gate();
    server.get = record.wait;
    await userEvent.click(go);
    await waitFor(() => expect(server.accepted).toHaveLength(1));
    // The record that is answered now already has this device's save in it.
    await record.open();
    await settle();
    await saved.open();
    await settle();
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(audio().paused).toBe(false);
  });
});

describe('a queued place that meets a newer one on opening', () => {
  it.each(['the text comes after the answer', 'the text comes before the answer'])('stops the audio when %s', async (order) => {
    remember(at('c1', 100));
    localStorage.setItem('audiobook.pending.b1', JSON.stringify({ stopped: at('c1', 100), interaction: at('c1', 100) }));
    const server = hosting(4, at('c1', 50));
    server.moveTo(9, at('c3', 300));
    app();
    const go = await ready('Continue listening');
    const held = gate();
    if (order === 'the text comes after the answer') server.text = held.wait;
    else server.get = held.wait;
    await userEvent.click(go);
    await settle();
    await held.open();
    await asked(server);
  });
});

describe('a place that could not be fetched and that the device does not know', () => {
  it('opens the first Chapter without playing, so that it can still be offered', async () => {
    writeRevision('b1', 4);
    const server = hosting(4, at('c3', 300));
    server.get = 'fail';
    app();
    const go = await ready('Start listening');
    server.get = 'ok';
    await userEvent.click(go);
    const banner = await screen.findByRole('region', { name: 'Resume' });
    expect(banner.textContent).toContain('Three, 5:00');
    await settle();
    expect(audio().paused).toBe(true);
    expect(server.accepted).toEqual([]);
  });

  it('is the same when the answer takes too long', async () => {
    writeRevision('b1', 4);
    const server = hosting(4, at('c3', 300));
    const held = gate();
    server.get = held.wait;
    vi.useFakeTimers({ shouldAdvanceTime: true });
    app();
    await button('Loading…');
    await act(() => vi.advanceTimersByTimeAsync(PLACE_WAIT_MS + 100));
    const go = await ready('Start listening');
    vi.useRealTimers();
    await userEvent.click(go);
    await held.open();
    expect(await screen.findByRole('region', { name: 'Resume' })).toBeTruthy();
    expect(server.accepted).toEqual([]);
  });
});

describe('the button after the end-of-Chapter Sleep Timer', () => {
  it('goes on with the next Chapter', async () => {
    const server = hosting(4, at('c1', 100));
    app();
    await press('Continue listening');
    await waitFor(() => expect(audio().currentTime).toBe(100));
    await act(async () => listeningState().view!.actions.startSleep('chapter'));
    act(() => {
      audio().tick(900);
      audio().ended = true;
      audio().paused = true;
      audio().dispatchEvent(new Event('ended'));
    });
    await userEvent.click(screen.getByRole('link', { name: '← Chapters' }));
    const go = await ready('Continue listening');
    audio().ended = true;
    // A real element stops saying it has ended once it has a new source.
    const load = vi.spyOn(audio(), 'load').mockImplementation(() => void (audio().ended = false));
    await userEvent.click(go);
    await waitFor(() => expect(audio().src).toContain('c2-1.m4a'));
    await waitFor(() => expect(audio().paused).toBe(false));
    expect(audio().currentTime).toBe(0);
    expect(path).toBe('/books/b1/chapters/c2');
    expect(load).toHaveBeenCalled();
    await waitFor(() => expect(server.record?.interaction.chapterId).toBe('c2'));
  });
});

describe('the Reading tab and what the server does not list', () => {
  it('shows a Book that only has a queued place, ahead of the others', async () => {
    const server = hosting(4, at('c1', 100));
    server.list = [{ bookId: 'b2', revision: 1, device: 'x', updatedAt: '', stopped: at('c1', 1), interaction: at('c1', 1), book: { durationSeconds: 2700, chapterCount: 3, stopped: located(1, 1) } }];
    server.titles = [{ id: 'b1', title: 'Book' }, { id: 'b2', title: 'Older' }];
    localStorage.setItem('audiobook.pending.b1', JSON.stringify({ stopped: at('c2', 30), interaction: at('c2', 30) }));
    localStorage.setItem('audiobook.place.b1', JSON.stringify({ stopped: at('c2', 30), interaction: at('c2', 30) }));
    writeSpot('b1', { title: 'Book', chapterCount: 3, durationSeconds: 2700, stopped: located(2, 30), interaction: located(2, 30) });
    localStorage.setItem('audiobook.pending.gone', JSON.stringify({ stopped: at('c2', 30) }));
    app('/reading');
    await button(/Older/);
    const cards = screen.getAllByRole('listitem').map((li) => li.textContent);
    expect(cards).toHaveLength(2);
    expect(cards[0]).toContain('Chapter 2 of 3');
    expect(server.accepted).toEqual([]);
  });

  it('shows the Book of the running session', async () => {
    const server = hosting(4);
    server.list = [];
    app('/books/b1/chapters/c2');
    await screen.findByText(/First of c2\./);
    await press('Play');
    await waitFor(() => expect(audio().paused).toBe(false));
    await userEvent.click(screen.getByRole('link', { name: 'Reading' }));
    expect(await screen.findByRole('button', { name: /Book.*Chapter 2 of 3/ })).toBeTruthy();
  });
});

/** No question: the Chapter plays from `offset` and its saves are accepted. */
async function playsUnasked(server: ReturnType<typeof hosting>, id: string, offset: number) {
  await waitFor(() => expect(audio().src).toContain(`${id}-1.m4a`));
  await waitFor(() => expect(audio().paused).toBe(false));
  await waitFor(() => expect(audio().currentTime).toBe(offset));
  await waitFor(() => expect(server.record?.interaction).toMatchObject({ chapterId: id, offset }));
  await settle();
  expect(screen.queryByRole('alertdialog')).toBeNull();
  expect(audio().paused).toBe(false);
}

describe('a record there is nothing to choose about', () => {
  it('is the one the Book page shows from the device, after having been told it by the server', async () => {
    writeRevision('b1', 4);
    const server = hosting(4, at('c1', 100));
    server.moveTo(9, at('c3', 300));
    const first = app();
    await ready('Continue listening');
    first.unmount();
    // Looking takes nothing.
    expect(readRevision('b1')).toBe(4);
    server.get = 'fail';
    app();
    const go = await ready('Continue listening');
    server.get = 'ok';
    await userEvent.click(go);
    await playsUnasked(server, 'c3', 300);
    expect(server.refused).toEqual([]);
  });

  it('is the one the Reading tab shows from the device', async () => {
    writeRevision('b1', 4);
    const server = hosting(4, at('c1', 100));
    server.moveTo(9, at('c1', 300));
    const first = app();
    await ready('Continue listening');
    first.unmount();
    offline();
    app('/reading');
    await userEvent.click(await button(/Book/));
    await waitFor(() => expect(readRevision('b1')).toBe(9));
  });

  it.each(['the text comes after the record', 'the text comes before the record'])(
    'is equal to what was shown from an entry without a revision, when %s',
    async (order) => {
      remember(at('c3', 300));
      const server = hosting(4, at('c1', 100));
      server.moveTo(9, at('c3', 300));
      server.get = 'fail';
      app();
      const go = await ready('Continue listening');
      server.get = 'ok';
      const held = gate();
      if (order === 'the text comes after the record') server.text = held.wait;
      else server.get = held.wait;
      await userEvent.click(go);
      await settle();
      await held.open();
      await playsUnasked(server, 'c3', 300);
    }
  );

  it('was written by this device, whose answer never arrived', async () => {
    remember(at('c1', 100));
    const server = hosting(4, at('c1', 100));
    server.moveTo(9, at('c3', 300));
    server.record!.device = deviceLabel();
    server.get = 'fail';
    app();
    const go = await ready('Continue listening');
    server.get = 'ok';
    await userEvent.click(go);
    await playsUnasked(server, 'c1', 100);
  });

  it('was written by this device, and a queued place meets it', async () => {
    remember(at('c2', 50));
    localStorage.setItem('audiobook.pending.b1', JSON.stringify({ stopped: at('c2', 50), interaction: at('c2', 50) }));
    const server = hosting(4, at('c1', 100));
    server.moveTo(9, at('c1', 300));
    server.record!.device = deviceLabel();
    app();
    await press('Continue listening');
    await playsUnasked(server, 'c2', 50);
    expect(readPending('b1')).toBeNull();
  });
});

describe('a record of this device after a sign-out', () => {
  it.each(['failed', 'was too slow'])('is asked about when the request of the Book page %s', async (how) => {
    writeRevision('b1', 9);
    const server = hosting(4, at('c1', 100));
    server.moveTo(9, at('c3', 300));
    server.record!.device = deviceLabel();
    clearLocalProgress();
    const held = gate();
    if (how === 'failed') server.get = 'fail';
    else server.get = held.wait;
    vi.useFakeTimers({ shouldAdvanceTime: true });
    app();
    await screen.findByRole('button', { name: /Loading|Start listening/ });
    if (how !== 'failed') await act(() => vi.advanceTimersByTimeAsync(PLACE_WAIT_MS + 100));
    const go = await ready('Start listening');
    vi.useRealTimers();
    server.get = 'ok';
    await userEvent.click(go);
    await question();
    await settle();
    expect(audio().paused).toBe(true);
    expect(server.accepted).toEqual([]);
    expect(server.record).toMatchObject({ revision: 9, stopped: { chapterId: 'c3' } });
    await held.open();
  });
});

describe('a queued place the Reading tab cannot show', () => {
  it('is not saved over with the older record', async () => {
    writeRevision('b1', 4);
    localStorage.setItem('audiobook.pending.b1', JSON.stringify({ stopped: at('c3', 300), interaction: at('c3', 300) }));
    const server = hosting(4, at('c1', 100));
    app('/reading');
    await userEvent.click(await screen.findByRole('link', { name: /Book/ }));
    expect((await screen.findByRole('region', { name: 'Resume' })).textContent).toContain('Three, 5:00');
    await settle();
    expect(audio().paused).toBe(true);
    expect(server.record?.stopped.chapterId).toBe('c3');
    expect(server.accepted.every((s) => s.stopped?.chapterId === 'c3')).toBe(true);
  });
});

describe('the button on a running session', () => {
  async function session(server: ReturnType<typeof hosting>) {
    app('/books/b1/chapters/c1');
    await screen.findByText(/First of c1\./);
    await press('Play');
    await waitFor(() => expect(audio().paused).toBe(false));
    await waitFor(() => expect(server.accepted.length).toBeGreaterThan(0));
    act(() => audio().tick(400));
  }

  it('resumes a Chapter whose earlier Part has ended but not the Chapter', async () => {
    const server = hosting(4);
    await session(server);
    await userEvent.click(screen.getByRole('link', { name: '← Chapters' }));
    // As while the next Part is fetched and the Listener pauses, or the fetch fails.
    act(() => audio().pause());
    audio().ended = true;
    await press('Continue listening');
    expect(path).toBe('/books/b1/chapters/c1');
    expect(audio().src).toContain('c1-1.m4a');
  });

  it('starts no audio while the question about another device is open', async () => {
    const server = hosting(4);
    await session(server);
    server.moveTo(9, at('c3', 300));
    await press('Pause');
    await question();
    await userEvent.click(screen.getByRole('link', { name: '← Chapters' }));
    await press('Continue listening');
    expect(path).toBe('/books/b1/chapters/c1');
    await question();
    expect(audio().paused).toBe(true);
    // The bar, the lock screen and the sheet use the same actions.
    await act(async () => listeningState().view!.actions.toggle());
    await act(async () => listeningState().view!.actions.seekToSentence('c1-s1'));
    await settle();
    expect(audio().paused).toBe(true);
  });
});

describe('what the device notes about the places', () => {
  it('does not note a record it did not take', async () => {
    const server = hosting(4, at('c1', 100));
    const saved = gate();
    server.put = saved.wait;
    writeRevision('b1', 4);
    writeSpot('b1', { title: 'Book', chapterCount: 3, durationSeconds: 2700, stopped: located(2, 5) }, 1);
    // A save that hangs longer than the tab waits, and that the list was answered before.
    server.list = [{ ...server.record, book: { durationSeconds: 2700, chapterCount: 3, stopped: located(1, 100) } }];
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const save = savePlace('b1', { stopped: at('c2', 5) });
    const timers = vi.spyOn(window, 'setTimeout');
    app('/reading');
    await screen.findByText('Loading…');
    // That may be the shell's, still asking who is signed in. The clock is moved once the tab waits for the server.
    await vi.waitFor(() => expect(timers).toHaveBeenCalledWith(expect.any(Function), PLACE_WAIT_MS));
    await act(() => vi.advanceTimersByTimeAsync(PLACE_WAIT_MS + 100));
    await button(/Book/);
    await saved.open();
    await save;
    await act(() => vi.advanceTimersByTimeAsync(100));
    expect(readSpot('b1')?.stopped?.chapterNumber).toBe(2);
  });

  it('notes the places of a save that failed', async () => {
    const server = hosting(4, at('c1', 100));
    const held = gate();
    server.get = held.wait;
    localStorage.setItem('audiobook.pending.b1', JSON.stringify({ stopped: at('c1', 1), interaction: at('c2', 7) }));
    vi.stubGlobal('fetch', vi.fn(async (_: unknown, init?: RequestInit) => (init?.method === 'PUT' ? json({ error: 'down' }, 500) : new Promise<Response>(() => {}))));
    const { result } = renderHook(() => useProgress({ manifest: book, chapter: book.chapters[2], sentences: [], time: 0, playing: false, pause: () => {} }));
    await act(async () => result.current.movedOn(3));
    await waitFor(() => expect(readSpot('b1')?.stopped?.chapterNumber).toBe(3));
    expect(readPending('b1')).not.toBeNull();
  });

  it('gives an older Book that is only looked at the time of its record', async () => {
    hosting(4, at('c1', 100));
    app();
    await ready('Continue listening');
    expect(readSpot('b1')?.at).toBe(Date.parse('2026-12-20T10:00:00Z'));
  });

  it('does not move a Book up for being looked at while the server cannot say', async () => {
    remember(at('c1', 100));
    const server = hosting(4, at('c1', 100));
    server.get = 'fail';
    app();
    await ready('Continue listening');
    expect(readSpot('b1')?.at).toBe(0);
  });

  it('forgets the last Chapter with everything else of a Listener', () => {
    localStorage.setItem('audiobook.last', JSON.stringify({ bookId: 'b1', chapterId: 'c1', title: 'Book' }));
    clearLocalProgress();
    expect(localStorage.getItem('audiobook.last')).toBeNull();
  });
});

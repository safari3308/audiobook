import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes, useLocation, useNavigate, type NavigateFunction } from 'react-router-dom';
import { I18nProvider } from '@lingui/react';
import { i18n } from '@lingui/core';
import { HostingRoot } from '../components/HostingRoot';
import { HostingShell } from '../components/HostingShell';
import { PLACE_WAIT_MS } from '../hooks/useBookPlace';
import { listeningAudio, readyListeningAudio } from '../lib/listeningAudio';
import { resetPlaybackTimers } from '../hooks/usePlaybackTimers';
import { lastPlaces, readRevision, writeRevision } from '../lib/progress';
import { readSpot, writeSpot } from '../lib/spot';
import { FakeAudio } from '../test/fakeAudio';
import { routeFetch } from '../test/helpers';
import { ListenBookPage } from './ListenBookPage';
import { ListenPage } from './ListenPage';
import { ReadingPage } from './ReadingPage';

const renders = vi.hoisted(() => ({ rows: 0 }));
vi.mock('../components/DownloadButton', () => ({
  DownloadButton: () => {
    renders.rows++; // drawn again only when the Chapter list is
    return null;
  },
}));

const chapter = (id: string, title: string, seconds: number) => ({
  id,
  title,
  durationSeconds: seconds,
  parts: [{ index: 1, audio: `audio/${id}-1.m4a`, timing: `timing/${id}-1.json`, durationSeconds: seconds, size: 1, firstSentence: '', lastSentence: '' }],
});
const manifest = (id: string, chapters: ReturnType<typeof chapter>[]) => ({
  id, title: 'Book', author: 'A', language: 'en', voice: 'v', publishedAt: '',
  durationSeconds: chapters.reduce((sum, c) => sum + c.durationSeconds, 0),
  chapters,
});
const book = manifest('b1', [chapter('c1', 'One', 900), chapter('c2', 'Two', 900), chapter('c3', 'Three', 900)]);
const single = manifest('b1', [chapter('c1', 'One', 900)]);

const file = (p: string) => `/api/library/books/b1/files/${p}`;
const chapterFiles = (id: string) => ({
  [file(`chapters/${id}.json`)]: { id, paragraphs: [{ kind: 'text', sentences: [{ id: `${id}-s1`, text: `First of ${id}.` }] }] },
  [file(`timing/${id}-1.json`)]: { part: 1, durationSeconds: 900, sentences: [{ id: `${id}-s1`, start: 0, end: 900 }] },
});

const place = (chapterId: string, offset: number) => ({ chapterId, part: 1, offset, sentenceIndex: 0 });
const record = (stopped?: ReturnType<typeof place>, interaction = stopped, revision = 4) => ({ bookId: 'b1', revision, device: 'tablet 1', stopped, interaction, updatedAt: '2026-12-27T10:00:00Z' });

let puts: { revision: number; stopped?: { chapterId: string; offset: number }; interaction?: { chapterId: string; offset: number } }[] = [];
let manifestLoads = 0;

function stub(more: Parameters<typeof routeFetch>[0] = {}, published: unknown = book) {
  let revision = 4;
  return routeFetch({
    '/api/me': { sub: 'u1', name: 'Ann', email: 'ann@example.com', role: 'basic' },
    '/api/library': [{ id: 'b1', title: 'Book', author: 'A', language: 'en', durationSeconds: 2700, publishedAt: '', chapterCount: 3 }],
    '/api/library/books/b1': () => {
      manifestLoads++;
      return published;
    },
    ...chapterFiles('c1'),
    ...chapterFiles('c2'),
    ...chapterFiles('c3'),
    'PUT /api/progress/b1': (init?: RequestInit) => {
      puts.push(JSON.parse(String(init?.body)));
      return new Response(JSON.stringify({ bookId: 'b1', revision: ++revision, device: 'x', updatedAt: '' }));
    },
    ...more,
  });
}

let path = '';
let go: NavigateFunction;
function Probe() {
  path = useLocation().pathname;
  go = useNavigate();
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
const press = async (name: string | RegExp) => userEvent.click(await button(name));
const press0 = (name: string) => userEvent.click(screen.getByRole('link', { name }));
const toBook = () => press0('← Chapters');
const offline = () => vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL) => {
  // The published files of a downloaded Book still answer.
  const published = { '/api/library/books/b1': book, ...chapterFiles('c2') } as Record<string, unknown>;
  if (published[String(input)]) return new Response(JSON.stringify(published[String(input)]));
  if (String(input) === '/api/me') return new Response(JSON.stringify({ sub: 'u1', name: 'Ann', email: 'a@b.c', role: 'basic' }));
  throw new TypeError('Failed to fetch');
}));
const remember = (bookId: string, places: object) => localStorage.setItem(`audiobook.place.${bookId}`, JSON.stringify(places));
/** The listener of this browser is the signed-in one, so what is stored is kept. */
const signedIn = () => localStorage.setItem('audiobook.listener', 'u1');

/** Waits for the Chapter page to play from `offset` of Chapter `id`. */
async function playingFrom(id: string, offset: number) {
  await waitFor(() => expect(audio().src).toContain(`${id}-1.m4a`));
  await waitFor(() => expect(audio().paused).toBe(false));
  await waitFor(() => expect(audio().currentTime).toBe(offset));
}

beforeEach(() => {
  puts = [];
  manifestLoads = 0;
  renders.rows = 0;
  FakeAudio.instances = [];
  signedIn();
  vi.stubGlobal('Audio', FakeAudio);
  vi.stubGlobal('caches', undefined);
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(() => {
  resetPlaybackTimers();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('the button of the Book page', () => {
  it('says "Start listening" for a Book never opened, shows no place, and plays the first Chapter', async () => {
    stub();
    app();
    const start = await button('Start listening');
    await waitFor(() => expect((start as HTMLButtonElement).disabled).toBe(false));
    expect(screen.queryByText(/of 3 ·/)).toBeNull();
    expect(screen.queryByRole('link', { name: 'Go to current Chapter' })).toBeNull();
    await userEvent.click(start);
    await playingFrom('c1', 0);
    expect(path).toBe('/books/b1/chapters/c1');
  });

  it('continues from the place, which stands under the title, and asks nothing about another device', async () => {
    stub({ 'GET /api/progress/b1': record(place('c2', 200)) });
    app();
    const go = await button('Continue listening');
    expect(screen.getByText('Chapter 2 of 3 · 3:20 · 40%')).toBeTruthy();
    expect(screen.getByRole('progressbar', { name: 'Share of the book' }).getAttribute('value')).toBe('40');
    // Looking writes nothing.
    expect(puts).toEqual([]);
    await userEvent.click(go);
    await playingFrom('c2', 200);
    await waitFor(() => expect(puts.length).toBeGreaterThan(0));
    // The save carries the revision of the record the place came from.
    expect(puts[0]).toMatchObject({ revision: 4, interaction: { chapterId: 'c2', offset: 200 } });
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(screen.queryByRole('region', { name: 'Resume' })).toBeNull();
  });

  it('opens the Chapter with the banner and waits when the two places are far apart', async () => {
    stub({ 'GET /api/progress/b1': record(place('c3', 100), place('c1', 100)) });
    app();
    const go = await button('Continue listening');
    expect(screen.getByText('Chapter 1 of 3 · 1:40 · 3%')).toBeTruthy();
    await userEvent.click(go);
    const banner = await screen.findByRole('region', { name: 'Resume' });
    expect(banner.textContent).toContain('One, 1:40');
    expect(banner.textContent).toContain('Three, 1:40');
    expect(path).toBe('/books/b1/chapters/c1');
    expect(audio().paused).toBe(true);
    expect(puts).toEqual([]);
  });

  it('listens again from the first Chapter at the end of the last one, without a banner', async () => {
    stub({ 'GET /api/progress/b1': record(place('c3', 896)) });
    app();
    await press('Listen again');
    await playingFrom('c1', 0);
    expect(screen.queryByRole('region', { name: 'Resume' })).toBeNull();
  });

  it('cannot be tapped until the place is known, and then uses what the device remembers after 3 seconds', async () => {
    remember('b1', { stopped: place('c2', 10), interaction: place('c2', 10) });
    let answer = (_: unknown) => {};
    stub({ 'GET /api/progress/b1': () => new Promise((resolve) => (answer = resolve)) });
    vi.useFakeTimers({ shouldAdvanceTime: true });
    app();
    const waiting = (await button('Loading…')) as HTMLButtonElement;
    expect(waiting.disabled).toBe(true);
    await act(() => vi.advanceTimersByTimeAsync(PLACE_WAIT_MS + 100));
    expect(await button('Continue listening')).toBeTruthy();
    expect(screen.getByText('Chapter 2 of 3 · 0:10 · 33%')).toBeTruthy();
    await act(async () => answer(record(place('c3', 896))));
    await act(() => vi.advanceTimersByTimeAsync(100));
    expect(screen.queryByRole('button', { name: 'Listen again' })).toBeNull();
    expect(screen.getByText('Chapter 2 of 3 · 0:10 · 33%')).toBeTruthy();
    // The late answer is still remembered.
    await waitFor(() => expect(lastPlaces('b1')?.stopped?.chapterId).toBe('c3'));
    expect(readRevision('b1')).toBe(0);
  });

  it('shows what the device remembers when offline, and plays from it', async () => {
    remember('b1', { stopped: place('c2', 30), interaction: place('c2', 30) });
    offline();
    app();
    await press('Continue listening');
    await waitFor(() => expect(audio().src).toContain('c2-1.m4a'));
    await waitFor(() => expect(audio().paused).toBe(false));
  });

  it('puts a place that waits to be sent before the server, and sends nothing', async () => {
    localStorage.setItem('audiobook.pending.b1', JSON.stringify({ stopped: place('c2', 40), interaction: place('c2', 40) }));
    stub({ 'GET /api/progress/b1': record(place('c3', 10)) });
    app();
    await button('Continue listening');
    expect(screen.getByText(/^Chapter 2 of 3/)).toBeTruthy();
    expect(puts).toEqual([]);
  });

  it('does not let an answer older than a save made here win', async () => {
    remember('b1', { stopped: place('c2', 50), interaction: place('c2', 50) });
    writeRevision('b1', 9);
    stub({ 'GET /api/progress/b1': record(place('c3', 10)) });
    app();
    await button('Continue listening');
    expect(screen.getByText(/^Chapter 2 of 3/)).toBeTruthy();
  });

  it('starts when no Chapter of the place is left', async () => {
    stub({ 'GET /api/progress/b1': record(place('gone', 10)) });
    app();
    await press('Start listening');
    await playingFrom('c1', 0);
    await waitFor(() => expect(puts.length).toBeGreaterThan(0));
    expect(puts[0].revision).toBe(4);
  });
});

describe('the Book page with the Listening Session on the Book', () => {
  async function session(published: typeof book = book, at = 100, chapterId = 'c1') {
    stub({}, published);
    app(`/books/b1/chapters/${chapterId}`);
    await screen.findByText(new RegExp(`First of ${chapterId}\\.`));
    await waitFor(() => expect(audio().src).toContain(`${chapterId}-1.m4a`));
    await press('Play');
    await waitFor(() => expect(audio().paused).toBe(false));
    act(() => audio().tick(at));
    await toBook();
  }

  it('shows where the session is, and opens its Chapter without loading the audio again', async () => {
    await session();
    await button('Continue listening');
    expect(screen.getByText('Chapter 1 of 3 · 1:40 · 3%')).toBeTruthy();
    const src = audio().src;
    const load = vi.spyOn(audio(), 'load');
    const rows = renders.rows;
    act(() => audio().tick(280));
    act(() => audio().tick(290));
    expect(screen.getByText('Chapter 1 of 3 · 4:50 · 10%')).toBeTruthy();
    // A new position redraws the line, not the Chapter list.
    expect(renders.rows).toBe(rows);
    await press('Continue listening');
    expect(path).toBe('/books/b1/chapters/c1');
    expect(audio().src).toBe(src);
    expect(audio().currentTime).toBe(290);
    expect(audio().paused).toBe(false);
    expect(load).not.toHaveBeenCalled();
  });

  it('plays when the session was paused', async () => {
    await session();
    await press('Pause');
    expect(audio().paused).toBe(true);
    await press('Continue listening');
    await waitFor(() => expect(audio().paused).toBe(false));
    expect(audio().currentTime).toBe(100);
    expect(path).toBe('/books/b1/chapters/c1');
  });

  it('listens again in a Book with one Chapter', async () => {
    await session(single, 898);
    await press('Listen again');
    await waitFor(() => expect(audio().currentTime).toBe(0));
    expect(audio().paused).toBe(false);
    expect(path).toBe('/books/b1/chapters/c1');
  });

  it('listens again from the first Chapter at the end of the last one', async () => {
    await session(book, 899, 'c3');
    await press('Listen again');
    await playingFrom('c1', 0);
    expect(path).toBe('/books/b1/chapters/c1');
  });

  it('loads the place again when the session is closed', async () => {
    await session();
    await userEvent.click(await button('Stop listening'));
    await waitFor(() => expect(screen.getByText('Chapter 1 of 3 · 1:40 · 3%')).toBeTruthy());
    await waitFor(() => expect((screen.getByRole('button', { name: 'Continue listening' }) as HTMLButtonElement).disabled).toBe(false));
    expect(audio().src).toBe('');
  });
});

describe('a tap while the session is on another Book', () => {
  const other = { ...book, id: 'b2', title: 'Other' };
  const files = Object.fromEntries(Object.entries(chapterFiles('c1')).map(([p, body]) => [p.replace('/b1/', '/b2/'), body]));

  /** The offsets saved for the other Book. */
  let sent: number[] = [];
  /** Listens to the other Book, then shows this one's page. */
  async function listeningElsewhere() {
    sent = [];
    stub({
      ...files,
      '/api/library/books/b2': other,
      'PUT /api/progress/b2': (init?: RequestInit) => {
        sent.push(JSON.parse(String(init?.body)).stopped.offset);
        return new Response(JSON.stringify({ bookId: 'b2', revision: sent.length, device: 'x', updatedAt: '' }));
      },
      'GET /api/progress/b1': record(place('c2', 200)),
    });
    app('/books/b2/chapters/c1');
    await screen.findByText(/First of c1\./);
    await waitFor(() => expect(audio().src).toContain('/b2/'));
    await press('Play');
    await waitFor(() => expect(audio().paused).toBe(false));
    act(() => audio().tick(50));
  }

  it('leaves audio that is playing alone until the next page has its own', async () => {
    await listeningElsewhere();
    await act(async () => void go('/books/b1'));
    const go2 = await button('Continue listening');
    const load = vi.spyOn(audio(), 'load');
    // Outside act: only what the tap itself does has happened.
    go2.click();
    expect(load).not.toHaveBeenCalled();
    expect(audio().src).toContain('/b2/');
    expect(audio().paused).toBe(false);
    await playingFrom('c2', 200);
    expect(audio().src).toContain('/b1/');
    expect(sent.at(-1)).toBe(50);
    expect(FakeAudio.instances).toHaveLength(1);
  });

  it('readies a paused element inside the tap, and keeps the place of that session', async () => {
    await listeningElsewhere();
    await press('Pause');
    await act(async () => void go('/books/b1'));
    const go2 = await button('Continue listening');
    const load = vi.spyOn(audio(), 'load');
    go2.click();
    expect(load).toHaveBeenCalledOnce();
    expect(audio().src).toBe('');
    await playingFrom('c2', 200);
    expect(sent.at(-1)).toBe(50);
  });
});

describe('the Chapter list', () => {
  it('marks the Chapter in words and goes to it', async () => {
    stub({ 'GET /api/progress/b1': record(place('c2', 200)) });
    app();
    await button('Continue listening');
    const current = screen.getByRole('link', { name: /You are here/ });
    expect(current.getAttribute('aria-current')).toBe('true');
    expect(current.textContent).toContain('Two');
    expect(screen.getAllByText('You are here')).toHaveLength(1);
    expect(Element.prototype.scrollIntoView).not.toHaveBeenCalled();
    await press0('Go to current Chapter');
    expect(Element.prototype.scrollIntoView).toHaveBeenCalledWith({ block: 'center' });
    expect(document.activeElement).toBe(current);
    expect(path).toBe('/books/b1');
  });
});

const listed = (stopped?: object, interaction = stopped, revision = 4) => ({
  ...record(undefined, undefined, revision),
  stopped: place('c2', 200),
  interaction: place('c2', 200),
  book: { durationSeconds: 2700, chapterCount: 3, stopped, interaction },
});
const located = (number: number, seconds: number) => ({
  chapterTitle: ['One', 'Two', 'Three'][number - 1], chapterNumber: number, chapterSeconds: seconds,
  bookSeconds: (number - 1) * 900 + seconds, chapterDurationSeconds: 900,
});

describe('the Reading tab', () => {
  const card = () => screen.findByRole('button', { name: /Book/ });

  it('shows the Chapter, time, share and words of the Book page without loading a manifest', async () => {
    stub({ '/api/progress': [listed(located(2, 200))] });
    app('/reading');
    const c = await card();
    expect(within(c).getByText('Two')).toBeTruthy();
    expect(within(c).getByText('Chapter 2 of 3 · 3:20 · 40%')).toBeTruthy();
    expect(within(c).getByText('Continue listening')).toBeTruthy();
    expect(manifestLoads).toBe(0);
    expect(puts).toEqual([]);
    expect(lastPlaces('b1')?.stopped?.chapterId).toBe('c2');
    expect(readRevision('b1')).toBe(0);
    await userEvent.click(c);
    await playingFrom('c2', 200);
    await waitFor(() => expect(puts.length).toBeGreaterThan(0));
    expect(puts[0].revision).toBe(4);
  });

  it('asks on the Chapter page when the places are far apart', async () => {
    stub({
      '/api/progress': [{ ...listed(located(3, 100), located(1, 100)), stopped: place('c3', 100), interaction: place('c1', 100) }],
      'GET /api/progress/b1': record(place('c3', 100), place('c1', 100)),
    });
    app('/reading');
    const c = await card();
    expect(within(c).getByText('Chapter 1 of 3 · 1:40 · 3%')).toBeTruthy();
    await userEvent.click(c);
    expect(await screen.findByRole('region', { name: 'Resume' })).toBeTruthy();
    expect(path).toBe('/books/b1/chapters/c1');
  });

  it.each([
    ['Listen again', listed(located(3, 898))],
    ['Start listening', listed()],
  ])('starts the first Chapter on "%s"', async (words, entry) => {
    stub({ '/api/progress': [entry] });
    app('/reading');
    const c = await card();
    expect(within(c).getByText(words)).toBeTruthy();
    await userEvent.click(c);
    await playingFrom('c1', 0);
    expect(path).toBe('/books/b1/chapters/c1');
  });

  it('shows what the device remembers when offline', async () => {
    remember('b1', { stopped: place('c2', 30), interaction: place('c2', 30) });
    writeSpot('b1', { title: 'Book', chapterCount: 3, durationSeconds: 2700, stopped: located(2, 30), interaction: located(2, 30) });
    offline();
    app('/reading');
    const c = await card();
    expect(within(c).getByText('Chapter 2 of 3 · 0:30 · 34%')).toBeTruthy();
    await userEvent.click(c);
    await waitFor(() => expect(audio().src).toContain('c2-1.m4a'));
    await waitFor(() => expect(audio().paused).toBe(false));
  });

  it('notes where the places are while listening, for when it is offline', async () => {
    stub();
    app('/books/b1/chapters/c2');
    await screen.findByText(/First of c2\./);
    await press('Play');
    await waitFor(() => expect(readSpot('b1')?.stopped?.chapterNumber).toBe(2));
  });

  it('shows what the device knows after 3 seconds, and only adds to it afterwards', async () => {
    remember('b1', { stopped: place('c2', 30), interaction: place('c2', 30) });
    writeSpot('b1', { title: 'Book', chapterCount: 3, durationSeconds: 2700, stopped: located(2, 30), interaction: located(2, 30) });
    let answer = (_: unknown) => {};
    stub({
      '/api/progress': () => new Promise((resolve) => (answer = resolve)),
      '/api/library': [{ id: 'b1', title: 'Book' }, { id: 'b2', title: 'Other' }],
    });
    vi.useFakeTimers({ shouldAdvanceTime: true });
    app('/reading');
    await screen.findByText('Loading…');
    await act(() => vi.advanceTimersByTimeAsync(PLACE_WAIT_MS + 100));
    expect(await card()).toBeTruthy();
    await act(async () => answer([listed(located(3, 100)), { ...listed(located(1, 5)), bookId: 'b2' }]));
    expect(await screen.findByRole('button', { name: /Other/ })).toBeTruthy();
    expect(screen.getByText('Chapter 2 of 3 · 0:30 · 34%')).toBeTruthy();
    expect(screen.queryByText('Chapter 3 of 3 · 1:40 · 70%')).toBeNull();
  });

  it('shows the running session, and the stored place once it has ended', async () => {
    // Another device saved after this one, so the server's answer is the newer.
    let revision = 4;
    stub({ '/api/progress': () => [listed(located(2, 200), located(2, 200), revision)] });
    app('/books/b1/chapters/c1');
    await screen.findByText(/First of c1\./);
    await press('Play');
    await waitFor(() => expect(audio().paused).toBe(false));
    act(() => audio().tick(100));
    await toBook();
    await userEvent.click(screen.getByRole('link', { name: 'Reading' }));
    expect(await screen.findByText('Chapter 1 of 3 · 1:40 · 3%')).toBeTruthy();
    await userEvent.click(await card());
    expect(path).toBe('/books/b1/chapters/c1');
    expect(audio().currentTime).toBe(100);
    await userEvent.click(screen.getByRole('link', { name: 'Reading' }));
    revision = 99;
    await userEvent.click(await button('Stop listening'));
    expect(await screen.findByText('Chapter 2 of 3 · 3:20 · 40%')).toBeTruthy();
  });
});

describe('the shared audio element before the next page', () => {
  it('is made ready inside the tap, unless it is playing', () => {
    const element = listeningAudio() as unknown as FakeAudio;
    const load = vi.spyOn(element, 'load');
    readyListeningAudio();
    expect(load).toHaveBeenCalledOnce();
    void element.play();
    element.src = 'blob:x';
    readyListeningAudio();
    expect(load).toHaveBeenCalledOnce();
    expect(element.src).toBe('blob:x');
  });
});

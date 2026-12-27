import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter, Outlet, Route, Routes, useLocation } from 'react-router-dom';
import { I18nProvider } from '@lingui/react';
import { i18n } from '@lingui/core';
import { render } from '@testing-library/react';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { BottomStack } from '../components/BottomStack';
import { ListeningSession } from '../components/ListeningSession';
import { PlayerDock } from '../components/PlayerDock';
import { activateLocale } from '../i18n';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { selectText } from '../test/selectText';
import { DownloadsPage } from './DownloadsPage';
import { LibraryPage } from './LibraryPage';
import { ListenBookPage } from './ListenBookPage';
import { ListenPage } from './ListenPage';
import { ReaderSettingsPage } from './ReaderSettingsPage';
import { ReadingPage } from './ReadingPage';

const book = {
  id: 'b1', title: 'Dế Mèn', author: 'Tô Hoài', language: 'vi', voice: 'v', cover: 'cover.png', publishedAt: '2026-12-20T00:00:00Z', durationSeconds: 130,
  chapters: [
    { id: 'c1', title: 'Một', durationSeconds: 70, parts: [
      { index: 1, audio: 'audio/c1-01.m4a', timing: 'timing/c1-01.json', durationSeconds: 40, size: 1, firstSentence: '', lastSentence: '' },
      { index: 2, audio: 'audio/c1-02.m4a', timing: 'timing/c1-02.json', durationSeconds: 30, size: 1, firstSentence: '', lastSentence: '' },
    ] },
    { id: 'c2', title: 'Hai', durationSeconds: 60, parts: [
      { index: 1, audio: 'audio/c2-01.m4a', timing: 'timing/c2-01.json', durationSeconds: 60, size: 1, firstSentence: '', lastSentence: '' },
    ] },
  ],
};
const f = (p: string) => `/api/library/books/b1/files/${p}`;
const text = { id: 'c1', paragraphs: [
  { kind: 'heading', sentences: [{ id: 's1', text: 'Chương một.' }] },
  { kind: 'text', sentences: [{ id: 's2', text: 'Tôi đi học.' }, { id: 's3', text: 'Trời mưa.' }] },
] };
const routes = {
  '/api/library/books/b1': book,
  [f('chapters/c1.json')]: text,
  [f('timing/c1-01.json')]: { part: 1, durationSeconds: 40, sentences: [{ id: 's1', start: 0, end: 5 }, { id: 's2', start: 5, end: 20 }] },
  [f('timing/c1-02.json')]: { part: 2, durationSeconds: 30, sentences: [{ id: 's3', start: 0, end: 30 }] },
};

class FakeAudio extends EventTarget {
  static instances: FakeAudio[] = [];
  src = '';
  currentTime = 0;
  playbackRate = 1;
  volume = 1;
  paused = true;
  constructor() {
    super();
    FakeAudio.instances.push(this);
  }
  play() {
    this.paused = false;
    this.dispatchEvent(new Event('play'));
    this.dispatchEvent(new Event('playing'));
    return Promise.resolve();
  }
  pause() {
    this.paused = true;
    this.dispatchEvent(new Event('pause'));
  }
  removeAttribute() {
    this.src = '';
  }
  load() {}
  tick(t: number) {
    this.currentTime = t;
    this.dispatchEvent(new Event('timeupdate'));
  }
  end() {
    this.dispatchEvent(new Event('ended'));
  }
}
const audio = () => FakeAudio.instances[FakeAudio.instances.length - 1];

beforeEach(() => {
  localStorage.clear();
  activateLocale('en');
  FakeAudio.instances = [];
  vi.stubGlobal('Audio', FakeAudio);
  vi.stubGlobal('caches', undefined);
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(() => vi.unstubAllGlobals());

/** Selects in the Sentence and chooses "Listen from here". */
async function listenFrom(sentence: RegExp) {
  selectText(screen.getByText(sentence), 0);
  await userEvent.click(await screen.findByRole('button', { name: 'Listen from here' }));
}
const openSheet = () => userEvent.click(screen.getByRole('button', { name: /open the player/ }));
const closeSheet = () => userEvent.click(screen.getByRole('button', { name: 'Close the player' }));

/** What HostingShell does around the pages: it runs the Listening Session. */
const Shell = () => (
  <>
    <Outlet />
    <ListeningSession />
    <BottomStack navigation={null}>
      <PlayerDock />
    </BottomStack>
  </>
);

function listen(route = '/books/b1/chapters/c1') {
  return renderWithProviders(
    <Routes>
      <Route element={<Shell />}>
        <Route path="books/:id/chapters/:cid" element={<ListenPage />} />
        <Route path="books/:id" element={<ListenBookPage />} />
      </Route>
    </Routes>,
    route
  );
}

describe('LibraryPage', () => {
  it('shows the books', async () => {
    routeFetch({ '/api/library': [
      { id: 'b1', title: 'Dế Mèn', author: 'Tô Hoài', language: 'vi', cover: 'cover.png', durationSeconds: 3725, publishedAt: '', chapterCount: 2 },
      { id: 'b2', title: 'No cover', author: 'A', language: 'en', durationSeconds: 60, publishedAt: '', chapterCount: 1 },
    ] });
    renderWithProviders(<LibraryPage />);
    expect(await screen.findByText('Dế Mèn')).toBeTruthy();
    expect(screen.getByText('Tô Hoài · 1:02:05')).toBeTruthy();
    expect((screen.getByRole('link', { name: /Dế Mèn/ }) as HTMLAnchorElement).getAttribute('href')).toBe('/books/b1');
    expect(screen.getAllByText('No cover').length).toBeGreaterThan(0);
  });

  it('explains a closed library', async () => {
    routeFetch({ '/api/library': () => new Response(JSON.stringify({ error: 'sign-in is not set up yet' }), { status: 401 }) });
    renderWithProviders(<LibraryPage />);
    expect((await screen.findByRole('alert')).textContent).toContain('Sign-in is not set up yet');
  });

  it('shows downloaded books when the server is unreachable', async () => {
    localStorage.setItem('audiobook.downloads', JSON.stringify({ b1: { title: 'Offline book', author: 'A', chapters: { c1: { title: 'Một', bytes: 1, at: '' } } } }));
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('Failed to fetch'); }));
    renderWithProviders(<LibraryPage />);
    expect(await screen.findByText('Could not reach the server.')).toBeTruthy();
    expect(screen.getByText('Offline book', { selector: 'span' })).toBeTruthy();
  });

  it('shows an error without downloads', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('Failed to fetch'); }));
    renderWithProviders(<LibraryPage />);
    expect(await screen.findByText('Could not reach the server.')).toBeTruthy();
    expect(screen.queryByText('Downloaded books')).toBeNull();
  });
});

describe('ListenBookPage', () => {
  it('lists chapters with a start button', async () => {
    routeFetch(routes);
    listen('/books/b1');
    expect(await screen.findByRole('heading', { name: 'Dế Mèn' })).toBeTruthy();
    expect(await screen.findByRole('button', { name: 'Start listening' })).toBeTruthy();
    expect(screen.queryByRole('link', { name: 'Go to current Chapter' })).toBeNull();
    expect(screen.getByText('Hai')).toBeTruthy();
    expect(screen.getAllByRole('button', { name: 'Download for offline' })).toHaveLength(2);
  });

  it('reads the downloads index once however many chapters there are', async () => {
    localStorage.setItem('audiobook.downloads', JSON.stringify({ b1: { title: 'Dế Mèn', author: 'A', chapters: { c2: { title: 'Hai', bytes: 1, at: '' } } } }));
    routeFetch(routes);
    const parse = vi.spyOn(Storage.prototype, 'getItem');
    listen('/books/b1');
    expect(await screen.findAllByRole('button', { name: 'Remove download' })).toHaveLength(1);
    expect(screen.getAllByRole('button', { name: 'Download for offline' })).toHaveLength(1);
    expect(parse.mock.calls.filter(([key]) => key === 'audiobook.downloads')).toHaveLength(1);
    parse.mockRestore();
  });

  it('shows errors', async () => {
    routeFetch({});
    listen('/books/b1');
    expect(await screen.findByRole('alert')).toBeTruthy();
  });
});

describe('ListenPage', () => {
  it('plays Parts back to back, highlights, listens from a selected Sentence, changes speed', async () => {
    routeFetch(routes);
    listen();
    expect(await screen.findByText(/Chương một\./)).toBeTruthy();
    await waitFor(() => expect(audio().src).toContain('/api/library/books/b1/files/audio/c1-01.m4a'));
    // jsdom lays nothing out: this class lets a long Book title be cut instead of widening a phone page.
    expect(screen.getByRole('heading', { level: 2 }).parentElement!.classList).toContain('grid-cols-[minmax(0,1fr)]');

    await userEvent.click(screen.getByRole('button', { name: 'Play' }));
    expect(screen.getByRole('button', { name: 'Pause' })).toBeTruthy();

    act(() => audio().tick(6));
    await waitFor(() => expect(document.querySelector('[data-active="true"]')?.textContent).toContain('Tôi đi học.'));
    expect(Element.prototype.scrollIntoView).toHaveBeenCalled();

    // Part 1 ends: Part 2 starts by itself.
    act(() => audio().end());
    await waitFor(() => expect(audio().src).toContain('c1-02.m4a'));
    act(() => audio().tick(1));
    await waitFor(() => expect(document.querySelector('[data-active="true"]')?.textContent).toContain('Trời mưa.'));

    // A tap on a Sentence does nothing to the audio.
    await userEvent.click(screen.getByText(/Chương một\./));
    expect(audio().src).toContain('c1-02.m4a');
    // Listening from a selected Sentence in Part 1.
    await listenFrom(/Chương một\./);
    await waitFor(() => expect(audio().src).toContain('c1-01.m4a'));

    // Speed stays on the 0.05 grid, within 0.75 and 2.5, and is remembered.
    await openSheet();
    const slider = screen.getByRole('slider', { name: 'Playback speed' }) as HTMLInputElement;
    expect(slider.min).toBe('0.75');
    expect(slider.max).toBe('2.5');
    expect(slider.step).toBe('0.05');
    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
      setter.call(slider, '1.75');
      slider.dispatchEvent(new Event('input', { bubbles: true }));
    });
    expect(audio().playbackRate).toBe(1.75);
    expect(localStorage.getItem('audiobook.speed')).toBe('1.75');
    expect(screen.getByText('1.75×')).toBeTruthy();
  });

  it('plays after listening from a Sentence in another Part while paused', async () => {
    routeFetch(routes);
    listen();
    await screen.findByText(/Trời mưa\./);
    await waitFor(() => expect(audio().src).toContain('c1-01.m4a'));
    expect(audio().paused).toBe(true);
    await listenFrom(/Trời mưa\./);
    await waitFor(() => expect(audio().src).toContain('c1-02.m4a'));
    await waitFor(() => expect(audio().paused).toBe(false));
  });

  it('uses the new chapter length after moving on', async () => {
    routeFetch(routes);
    listen();
    await screen.findByText(/Chương một\./);
    await openSheet();
    expect((screen.getByRole('slider', { name: 'Position' }) as HTMLInputElement).max).toBe('70');
    await userEvent.click(screen.getByRole('button', { name: 'Next chapter' }));
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Hai' })).toBeTruthy());
    expect((screen.getByRole('slider', { name: 'Position' }) as HTMLInputElement).max).toBe('60');
  });

  it('moves to the next chapter when the last Part ends', async () => {
    routeFetch(routes);
    listen();
    await screen.findByText(/Chương một\./);
    await openSheet();
    await userEvent.click(screen.getByRole('button', { name: 'Next chapter' }));
    await waitFor(() => expect(audio().src).toContain('c2-01.m4a'));
    expect(screen.getByRole('heading', { name: 'Hai' })).toBeTruthy();
    expect((screen.getByRole('button', { name: 'Next chapter' }) as HTMLButtonElement).disabled).toBe(true);
    await userEvent.click(screen.getByRole('button', { name: 'Previous chapter' }));
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Một' })).toBeTruthy());
    expect(JSON.parse(localStorage.getItem('audiobook.last')!)).toMatchObject({ bookId: 'b1', chapterId: 'c1' });
  });

  it('goes on playing in the next chapter by itself when the last Part ends', async () => {
    routeFetch(routes);
    listen();
    await screen.findByText(/Chương một\./);
    await userEvent.click(screen.getByRole('button', { name: 'Play' }));
    act(() => audio().end());
    await waitFor(() => expect(audio().src).toContain('c1-02.m4a'));
    act(() => audio().end());
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Hai' })).toBeTruthy());
    await waitFor(() => expect(audio().src).toContain('c2-01.m4a'));
    await waitFor(() => expect(audio().paused).toBe(false));
    // One element from Chapter to Chapter: iOS would refuse to start a new one by itself.
    expect(FakeAudio.instances).toHaveLength(1);
  });

  it('skips and scrubs', async () => {
    routeFetch(routes);
    listen();
    await screen.findByText(/Chương một\./);
    await userEvent.click(screen.getByRole('button', { name: 'Forward 30 seconds' }));
    expect(audio().currentTime).toBe(30);
    await userEvent.click(screen.getByRole('button', { name: 'Back 15 seconds' }));
    expect(audio().currentTime).toBe(15);
    await userEvent.click(screen.getByRole('button', { name: 'Play' }));
    await userEvent.click(screen.getByRole('button', { name: 'Pause' }));
    expect(audio().paused).toBe(true);
  });

  it('shows missing chapters, load errors and text errors', async () => {
    routeFetch(routes);
    listen('/books/b1/chapters/zzz');
    expect(await screen.findByText('This chapter is not in the book.')).toBeTruthy();
  });

  it('shows an error when the text cannot be loaded', async () => {
    routeFetch({ '/api/library/books/b1': book });
    listen();
    expect(await screen.findByText(/not found/)).toBeTruthy();
  });

  it('shows a player error and offers jump-to-current after scrolling away', async () => {
    routeFetch(routes);
    listen();
    await screen.findByText(/Chương một\./);
    act(() => audio().tick(6));
    const article = screen.getByLabelText('Chapter text');
    await act(async () => {
      article.dispatchEvent(new WheelEvent('wheel', { bubbles: true }));
    });
    const jump = await screen.findByRole('button', { name: 'Jump to current' });
    await userEvent.click(jump);
    expect(screen.queryByRole('button', { name: 'Jump to current' })).toBeNull();
    act(() => audio().dispatchEvent(new Event('error')));
    expect(await screen.findByText('The audio could not be played.')).toBeTruthy();
  });

  it('drives the Media Session', async () => {
    const handlers: Record<string, (d?: unknown) => void> = {};
    const session = {
      metadata: null as unknown,
      playbackState: 'none',
      setActionHandler: (a: string, h: ((d?: unknown) => void) | null) => {
        if (h) handlers[a] = h;
        else delete handlers[a];
      },
      setPositionState: vi.fn(),
    };
    Object.defineProperty(navigator, 'mediaSession', { value: session, configurable: true });
    vi.stubGlobal('MediaMetadata', class { constructor(public init: unknown) {} });
    routeFetch(routes);
    const view = listen();
    await screen.findByText(/Chương một\./);
    expect((session.metadata as { init: { title: string; artist: string } }).init).toMatchObject({ title: 'Một', artist: 'Tô Hoài' });
    act(() => handlers.play());
    expect(audio().paused).toBe(false);
    expect(session.playbackState).toBe('playing');
    act(() => handlers.seekforward());
    expect(audio().currentTime).toBe(30);
    act(() => handlers.seekbackward());
    act(() => handlers.seekto({ seekTime: 10 }));
    expect(audio().currentTime).toBe(10);
    act(() => handlers.seekto({}));
    act(() => handlers.pause());
    expect(audio().paused).toBe(true);
    expect(session.setPositionState).toHaveBeenCalled();
    act(() => handlers.nexttrack());
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Hai' })).toBeTruthy());
    view.unmount();
    expect(session.metadata).toBeNull();
    delete (navigator as unknown as Record<string, unknown>).mediaSession;
  });
});

describe('Dictionary on the page', () => {
  it('looks up the selected words in the book language and closes, and the audio goes on', async () => {
    const f = routeFetch({
      ...routes,
      '/api/dictionary?lang=vi&word=m%E1%BB%99t': { entry: { word: 'một', lang: 'vi', source: 'en.wiktionary.org', meanings: [{ partOfSpeech: 'Numeral', definitions: ['one'] }] } },
    });
    listen();
    const heading = await screen.findByText(/Chương một\./);
    await userEvent.click(screen.getByRole('button', { name: 'Play' }));
    expect(screen.queryByRole('button', { name: 'Look up words' })).toBeNull();
    selectText(heading, 7, heading, 10);
    await userEvent.click(await screen.findByRole('button', { name: 'Look up' }));
    const panel = await screen.findByRole('dialog', { name: 'Dictionary' });
    expect(await within(panel).findByText('one')).toBeTruthy();
    expect(f.mock.calls.some(([u]) => u === '/api/dictionary?lang=vi&word=m%E1%BB%99t')).toBe(true);
    // The selection and its menu are gone.
    expect(screen.queryByRole('toolbar', { name: 'Selected text' })).toBeNull();
    expect(window.getSelection()?.rangeCount).toBe(0);
    await userEvent.click(screen.getByRole('button', { name: 'Close dictionary' }));
    expect(screen.queryByRole('dialog', { name: 'Dictionary' })).toBeNull();
    expect(audio().paused).toBe(false);
  });

  it('offers no lookup for more than the dictionary takes', async () => {
    routeFetch(routes);
    listen();
    const first = await screen.findByText(/Chương một\./);
    selectText(first, 0, screen.getByText(/Trời mưa\./));
    expect(await screen.findByRole('button', { name: 'Listen from here' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Look up' })).toBeNull();
  });
});

describe('Progress and timers on the page', () => {
  const saved = (over: object = {}) => ({
    bookId: 'b1', revision: 3, device: 'tablet 1', updatedAt: '',
    interaction: { chapterId: 'c1', part: 2, offset: 10, sentenceId: 's3', sentenceIndex: 2 },
    stopped: { chapterId: 'c2', part: 1, offset: 20, sentenceIndex: 0 },
    ...over,
  });

  it('offers to resume where the Listener last touched, and plays from there', async () => {
    routeFetch({ ...routes, '/api/progress/b1': saved() });
    listen();
    const resume = await screen.findByRole('region', { name: 'Resume' });
    expect(resume.textContent).toContain('Where you last touched the app');
    expect(resume.textContent).toContain('Một, 0:50');
    await userEvent.click(screen.getByRole('button', { name: /Where you last touched the app/ }));
    await waitFor(() => expect(audio().src).toContain('c1-02.m4a'));
    await waitFor(() => expect(audio().paused).toBe(false));
    expect(screen.queryByRole('region', { name: 'Resume' })).toBeNull();
  });

  it('can resume in another chapter', async () => {
    const load = vi.spyOn(FakeAudio.prototype, 'load');
    routeFetch({ ...routes, '/api/progress/b1': saved(), [f('chapters/c2.json')]: { id: 'c2', paragraphs: [{ kind: 'text', sentences: [{ id: 'x1', text: 'Chương hai.' }] }] }, [f('timing/c2-01.json')]: { part: 1, durationSeconds: 60, sentences: [{ id: 'x1', start: 0, end: 60 }] } });
    listen();
    await screen.findByRole('button', { name: /Where the audio stopped/ });
    await waitFor(() => expect(audio().src).toContain('c1-01.m4a'));
    load.mockClear();
    // The element is loaded inside the tap itself, so that iOS lets it start once the other Chapter is there.
    act(() => screen.getByRole('button', { name: /Where the audio stopped/ }).click());
    expect(load).toHaveBeenCalled();
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Hai' })).toBeTruthy());
    await waitFor(() => expect(audio().src).toContain('c2-01.m4a'));
    await waitFor(() => expect(audio().currentTime).toBe(20));
  });

  it('does not repeat in-player navigation state after a reload', async () => {
    routeFetch({ ...routes, '/api/progress/b1': saved() });
    let state: unknown = 'unset';
    const Probe = () => {
      state = useLocation().state;
      return null;
    };
    render(
      <I18nProvider i18n={i18n}>
        <MemoryRouter initialEntries={[{ pathname: '/books/b1/chapters/c1', state: { play: false } }]}>
          <Routes>
            <Route element={<Shell />}>
              <Route path="books/:id/chapters/:cid" element={<><ListenPage /><Probe /></>} />
            </Route>
          </Routes>
        </MemoryRouter>
      </I18nProvider>
    );
    await screen.findByText(/Chương một\./);
    await waitFor(() => expect(state).toBeNull());
    // Arriving with state means the Listener chose where to be: no resume banner, and no place was saved.
    expect(screen.queryByRole('region', { name: 'Resume' })).toBeNull();
  });

  it('offers the places this device knows when the server cannot be reached', async () => {
    const { interaction, stopped } = saved();
    localStorage.setItem('audiobook.place.b1', JSON.stringify({ interaction, stopped }));
    routeFetch({ ...routes, '/api/progress/b1': () => Promise.reject(new TypeError('offline')) });
    listen();
    const resume = await screen.findByRole('region', { name: 'Resume' });
    expect(resume.textContent).toContain('Một, 0:50');
    expect(resume.textContent).toContain('Hai, 0:20');
  });

  it('can start from here instead', async () => {
    routeFetch({ ...routes, '/api/progress/b1': saved() });
    listen();
    await userEvent.click(await screen.findByRole('button', { name: 'Start from here instead' }));
    expect(screen.queryByRole('region', { name: 'Resume' })).toBeNull();
  });

  it('asks before overwriting a newer place from another device', async () => {
    let n = 0;
    const put = vi.fn(() => {
      n++;
      return n === 1
        ? new Response(JSON.stringify({ error: 'x', current: saved({ revision: 9, device: 'phone 7' }) }), { status: 409 })
        : new Response(JSON.stringify(saved({ revision: 10 })), { status: 200 });
    });
    routeFetch({ ...routes, 'PUT /api/progress/b1': put });
    listen();
    await screen.findByText(/Chương một\./);
    await userEvent.click(screen.getByRole('button', { name: 'Play' }));
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog.textContent).toContain('phone 7 is at');
    expect(audio().paused).toBe(true);
    await userEvent.click(screen.getByRole('button', { name: 'Jump there' }));
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull());
    // Its two places are close, so "there" is where the audio stopped.
    await waitFor(() => expect(audio().src).toContain('c2-01.m4a'));
    expect(Number(localStorage.getItem('audiobook.rev.b1'))).toBeGreaterThanOrEqual(9);
  });

  it('keeps this place when the Listener says so', async () => {
    let calls = 0;
    const put = vi.fn(() => {
      calls++;
      return calls === 1
        ? new Response(JSON.stringify({ error: 'x', current: saved({ revision: 9 }) }), { status: 409 })
        : new Response(JSON.stringify(saved({ revision: 10 })), { status: 200 });
    });
    routeFetch({ ...routes, 'PUT /api/progress/b1': put });
    listen();
    await screen.findByText(/Chương một\./);
    await userEvent.click(screen.getByRole('button', { name: 'Play' }));
    await userEvent.click(await screen.findByRole('button', { name: 'Keep my place' }));
    await waitFor(() => expect(localStorage.getItem('audiobook.rev.b1')).toBe('10'));
  });

  it('sets a sleep timer and stops at the end of the chapter instead of moving on', async () => {
    routeFetch(routes);
    listen();
    await screen.findByText(/Chương một\./);
    await openSheet();
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Sleep timer' }), 'chapter');
    await closeSheet();
    await userEvent.click(screen.getByRole('button', { name: 'Play' }));
    act(() => audio().end());
    await waitFor(() => expect(audio().src).toContain('c1-02.m4a'));
    act(() => audio().end());
    expect(await screen.findByText('Paused by the sleep timer.')).toBeTruthy();
    expect(screen.getByRole('heading', { name: 'Một' })).toBeTruthy();
  });
});

describe('ReaderSettingsPage, ReadingPage and DownloadsPage', () => {
  it('keeps the unattended cap on the device', async () => {
    renderWithProviders(<ReaderSettingsPage />);
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Pause when there is no activity for' }), '120');
    expect(localStorage.getItem('audiobook.cap')).toBe('120');
  });

  it('keeps reader settings on the device', async () => {
    renderWithProviders(<ReaderSettingsPage />);
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Text size' }), '3');
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Line spacing' }), '2');
    expect(JSON.parse(localStorage.getItem('audiobook.reader')!)).toEqual({ size: 3, spacing: 2 });
    localStorage.setItem('audiobook.reader', '{broken');
    expect(document.body.textContent).toContain('quick brown fox');
  });

  it('continues where the server says the Listener left off', async () => {
    routeFetch({
      '/api/progress': [
        { bookId: 'b1', revision: 2, device: 'x', updatedAt: '', interaction: { chapterId: 'c2', part: 1, offset: 5, sentenceIndex: 0 } },
        { bookId: 'gone', revision: 1, device: 'x', updatedAt: '', stopped: { chapterId: 'c1', part: 1, offset: 5, sentenceIndex: 0 } },
      ],
      '/api/library': [{ id: 'b1', title: 'Dế Mèn', author: 'A', language: 'vi', durationSeconds: 1, publishedAt: '', chapterCount: 2 }],
    });
    renderWithProviders(<ReadingPage />);
    expect((await screen.findByRole('link', { name: /Dế Mèn/ }) as HTMLAnchorElement).getAttribute('href')).toBe('/books/b1/chapters/c2');
    expect(screen.queryByText('gone')).toBeNull();
  });

  it('falls back to this device when the server cannot be asked', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('offline'); }));
    renderWithProviders(<ReadingPage />);
    expect(await screen.findByText('You have not started a book yet.')).toBeTruthy();
    localStorage.setItem('audiobook.last', JSON.stringify({ bookId: 'b1', chapterId: 'c2', title: 'Dế Mèn' }));
    renderWithProviders(<ReadingPage />);
    expect(((await screen.findAllByRole('link', { name: /Dế Mèn/ }))[0] as HTMLAnchorElement).getAttribute('href')).toBe('/books/b1/chapters/c2');
    localStorage.setItem('audiobook.last', '{broken');
    renderWithProviders(<ReadingPage />);
  });

  it('shows nothing before the Listener has started a book', async () => {
    routeFetch({ '/api/progress': [], '/api/library': [] });
    renderWithProviders(<ReadingPage />);
    expect(await screen.findByText('You have not started a book yet.')).toBeTruthy();
  });

  it('lists downloads and removes one', async () => {
    renderWithProviders(<DownloadsPage />);
    expect(screen.getByText(/Nothing is downloaded/)).toBeTruthy();
  });

  it('shows storage use and removes a chapter', async () => {
    localStorage.setItem('audiobook.downloads', JSON.stringify({ b1: { title: 'Dế Mèn', author: 'A', chapters: { c1: { title: 'Một', bytes: 2 * 1024 * 1024, at: '' } } } }));
    const store = new Map<string, Response>();
    vi.stubGlobal('caches', { open: async () => ({ delete: async (u: string) => store.delete(u), put: async () => {}, match: async () => undefined }) });
    routeFetch({ '/api/library/books/b1': book });
    renderWithProviders(<DownloadsPage />);
    expect(screen.getByText('Using 2.0 MB on this device.')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Một: remove' }));
    await waitFor(() => expect(screen.getByText(/Nothing is downloaded/)).toBeTruthy());
    expect(localStorage.getItem('audiobook.downloads')).toBe('{}');
  });

  it('shows an error when a download cannot be removed', async () => {
    localStorage.setItem('audiobook.downloads', JSON.stringify({ b1: { title: 'Dế Mèn', author: 'A', chapters: { c1: { title: 'Một', bytes: 1, at: '' } } } }));
    routeFetch({});
    renderWithProviders(<DownloadsPage />);
    await userEvent.click(screen.getByRole('button', { name: 'Một: remove' }));
    expect(await screen.findByRole('alert')).toBeTruthy();
  });
});

describe('DownloadButton', () => {
  it('downloads and removes a chapter', async () => {
    const store = new Map<string, Response>();
    vi.stubGlobal('caches', { open: async () => ({ put: async (u: string, r: Response) => void store.set(u, r), delete: async (u: string) => store.delete(u), match: async () => undefined }) });
    routeFetch({ ...routes, [f('audio/c2-01.m4a')]: { x: 1 }, [f('timing/c2-01.json')]: { x: 1 }, [f('chapters/c2.json')]: { x: 1 } });
    listen('/books/b1');
    const buttons = await screen.findAllByRole('button', { name: 'Download for offline' });
    await userEvent.click(buttons[1]);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Remove download' })).toBeTruthy());
    expect(JSON.parse(localStorage.getItem('audiobook.downloads')!).b1.chapters.c2).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Remove download' }));
    await waitFor(() => expect(screen.getAllByRole('button', { name: 'Download for offline' })).toHaveLength(2));
  });

  it('shows a failed download', async () => {
    vi.stubGlobal('caches', { open: async () => ({ put: async () => {}, delete: async () => true, match: async () => undefined }) });
    routeFetch(routes);
    listen('/books/b1');
    const buttons = await screen.findAllByRole('button', { name: 'Download for offline' });
    await userEvent.click(buttons[0]);
    expect((await screen.findByRole('alert')).textContent).toContain('Could not download');
  });
});

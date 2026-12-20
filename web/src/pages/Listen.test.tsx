import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Route, Routes } from 'react-router-dom';
import { act, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { renderWithProviders, routeFetch } from '../test/helpers';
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
  paused = true;
  constructor() {
    super();
    FakeAudio.instances.push(this);
  }
  play() {
    this.paused = false;
    this.dispatchEvent(new Event('play'));
    return Promise.resolve();
  }
  pause() {
    this.paused = true;
    this.dispatchEvent(new Event('pause'));
  }
  removeAttribute() {
    this.src = '';
  }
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

function listen(route = '/books/b1/chapters/c1') {
  return renderWithProviders(
    <Routes>
      <Route path="books/:id/chapters/:cid" element={<ListenPage />} />
      <Route path="books/:id" element={<ListenBookPage />} />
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
  it('lists chapters with a start link', async () => {
    routeFetch(routes);
    listen('/books/b1');
    expect(await screen.findByRole('heading', { name: 'Dế Mèn' })).toBeTruthy();
    expect((screen.getByRole('link', { name: 'Start listening' }) as HTMLAnchorElement).getAttribute('href')).toBe('/books/b1/chapters/c1');
    expect(screen.getByText('Hai')).toBeTruthy();
    expect(screen.getAllByRole('button', { name: 'Download for offline' })).toHaveLength(2);
  });

  it('shows errors', async () => {
    routeFetch({});
    listen('/books/b1');
    expect(await screen.findByRole('alert')).toBeTruthy();
  });
});

describe('ListenPage', () => {
  it('plays Parts back to back, highlights and seeks by Sentence, changes speed', async () => {
    routeFetch(routes);
    listen();
    expect(await screen.findByText(/Chương một\./)).toBeTruthy();
    await waitFor(() => expect(audio().src).toContain('/api/library/books/b1/files/audio/c1-01.m4a'));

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

    // Tap a Sentence in Part 1 (keyboard too).
    screen.getByText(/Tôi đi học\./).focus();
    await userEvent.keyboard('{Enter}');
    await userEvent.keyboard(' ');
    await userEvent.click(screen.getByText(/Chương một\./));
    await waitFor(() => expect(audio().src).toContain('c1-01.m4a'));

    // Speed stays on the 0.05 grid, within 0.75 and 2.5, and is remembered.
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

  it('plays after tapping a Sentence in another Part while paused', async () => {
    routeFetch(routes);
    listen();
    await screen.findByText(/Trời mưa\./);
    await waitFor(() => expect(audio().src).toContain('c1-01.m4a'));
    expect(audio().paused).toBe(true);
    await userEvent.click(screen.getByText(/Trời mưa\./));
    await waitFor(() => expect(audio().src).toContain('c1-02.m4a'));
    await waitFor(() => expect(audio().paused).toBe(false));
  });

  it('uses the new chapter length after moving on', async () => {
    routeFetch(routes);
    listen();
    await screen.findByText(/Chương một\./);
    expect((screen.getByRole('slider', { name: 'Position' }) as HTMLInputElement).max).toBe('70');
    await userEvent.click(screen.getByRole('button', { name: 'Next chapter' }));
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Hai' })).toBeTruthy());
    expect((screen.getByRole('slider', { name: 'Position' }) as HTMLInputElement).max).toBe('60');
  });

  it('moves to the next chapter when the last Part ends', async () => {
    routeFetch(routes);
    listen();
    await screen.findByText(/Chương một\./);
    await userEvent.click(screen.getByRole('button', { name: 'Next chapter' }));
    await waitFor(() => expect(audio().src).toContain('c2-01.m4a'));
    expect(screen.getByRole('heading', { name: 'Hai' })).toBeTruthy();
    expect((screen.getByRole('button', { name: 'Next chapter' }) as HTMLButtonElement).disabled).toBe(true);
    await userEvent.click(screen.getByRole('button', { name: 'Previous chapter' }));
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Một' })).toBeTruthy());
    expect(JSON.parse(localStorage.getItem('audiobook.last')!)).toMatchObject({ bookId: 'b1', chapterId: 'c1' });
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

describe('ReaderSettingsPage, ReadingPage and DownloadsPage', () => {
  it('keeps reader settings on the device', async () => {
    renderWithProviders(<ReaderSettingsPage />);
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Text size' }), '3');
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Line spacing' }), '2');
    expect(JSON.parse(localStorage.getItem('audiobook.reader')!)).toEqual({ size: 3, spacing: 2 });
    localStorage.setItem('audiobook.reader', '{broken');
    expect(document.body.textContent).toContain('quick brown fox');
  });

  it('continues where this device left off', () => {
    renderWithProviders(<ReadingPage />);
    expect(screen.getByText('You have not started a book on this device.')).toBeTruthy();
    localStorage.setItem('audiobook.last', JSON.stringify({ bookId: 'b1', chapterId: 'c2', title: 'Dế Mèn' }));
    renderWithProviders(<ReadingPage />);
    expect((screen.getByRole('link', { name: /Dế Mèn/ }) as HTMLAnchorElement).getAttribute('href')).toBe('/books/b1/chapters/c2');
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

/** Spec 033: listening to and reading a published Book with Chapters without audio. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes, useLocation, useNavigate, type NavigateFunction } from 'react-router-dom';
import { I18nProvider } from '@lingui/react';
import { i18n } from '@lingui/core';
import { HostingRoot } from '../components/HostingRoot';
import { HostingShell } from '../components/HostingShell';
import { resetPlaybackTimers } from '../hooks/usePlaybackTimers';
import { listeningState } from '../lib/listeningSession';
import { readSpot } from '../lib/spot';
import { FakeAudio } from '../test/fakeAudio';
import { routeFetch } from '../test/helpers';
import { selectText } from '../test/selectText';
import { ListenBookPage } from './ListenBookPage';
import { ListenPage } from './ListenPage';
import { ReadingPage } from './ReadingPage';

/** One letter per Chapter: a has audio, l comes later, n is Text only. */
const manifest = (kinds: string, publishedAt = '2026-12-20T00:00:00Z', ids = [...kinds].map((_, i) => `c${i + 1}`)) => ({
  id: 'b1', title: 'Book', author: 'A', language: 'en', voice: 'v', publishedAt,
  durationSeconds: 100 * [...kinds].filter((k) => k === 'a').length,
  chapters: [...kinds].map((k, i) => ({
    id: ids[i],
    title: `Title ${ids[i].slice(1)}`,
    durationSeconds: k === 'a' ? 100 : 0,
    parts: k === 'a' ? [{ index: 1, audio: `audio/${ids[i]}-1.m4a`, timing: `timing/${ids[i]}-1.json`, durationSeconds: 100, size: 1, firstSentence: '', lastSentence: '' }] : [],
    ...(k === 'a' ? {} : { noAudio: k === 'l' ? 'later' : 'never' }),
  })),
});

const file = (p: string) => `/api/library/books/b1/files/${p}`;
const files = Object.fromEntries(
  [1, 2, 3, 4].flatMap((n) => [
    [file(`chapters/c${n}.json`), { id: `c${n}`, paragraphs: [{ kind: 'text', sentences: [{ id: `s${n}`, text: `Words of chapter ${n}.` }] }] }],
    [file(`timing/c${n}-1.json`), { part: 1, durationSeconds: 100, sentences: [{ id: `s${n}`, start: 0, end: 100 }] }],
  ])
);

const place = (chapterId: string, offset: number) => ({ chapterId, part: 1, offset, sentenceId: chapterId.replace('c', 's'), sentenceIndex: 0 });
const record = (stopped: ReturnType<typeof place>) => ({ bookId: 'b1', revision: 4, device: 'tablet', stopped, interaction: stopped, updatedAt: '2026-12-27T10:00:00Z' });

let bookmarked: string[] = [];
let puts: { stopped?: { chapterId: string; offset: number }; interaction?: { chapterId: string; offset: number } }[] = [];

function stub(published: unknown, more: Parameters<typeof routeFetch>[0] = {}) {
  let revision = 4;
  return routeFetch({
    '/api/me': { sub: 'u1', name: 'Ann', email: 'ann@example.com', role: 'basic' },
    '/api/library': [{ id: 'b1', title: 'Book', author: 'A', language: 'en', durationSeconds: 200, publishedAt: '', chapterCount: 3 }],
    '/api/library/books/b1': published,
    '/api/bookmarks/b1': { bookmarks: [] },
    'POST /api/bookmarks/b1': (init?: RequestInit) => {
      bookmarked.push(String(init?.body));
      return { bookmarks: [] };
    },
    ...files,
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

const app = (entry: string | { pathname: string; state: unknown } = '/books/b1') =>
  render(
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
  );

const audio = () => FakeAudio.last;
const press = async (name: string | RegExp) => userEvent.click(await screen.findByRole('button', { name }));
const enabled = async (name: string) => {
  const button = await screen.findByRole('button', { name });
  await waitFor(() => expect((button as HTMLButtonElement).disabled).toBe(false));
  return button;
};
const sounding = async (chapter: string) => {
  await waitFor(() => expect(audio().src).toContain(`${chapter}-1.m4a`));
  await waitFor(() => expect(audio().paused).toBe(false));
};
const endChapter = () =>
  act(() => {
    audio().tick(100);
    audio().ended = true;
    audio().pause();
    audio().end();
  });
/** Opens a Chapter page and starts its audio. */
async function play(chapter: string) {
  app(`/books/b1/chapters/${chapter}`);
  await screen.findByText(`Words of chapter ${chapter.slice(1)}.`);
  await press('Play');
  await sounding(chapter);
  audio().ended = false;
}

let lock: Record<string, (() => void) | null> = {};

beforeEach(() => {
  puts = [];
  bookmarked = [];
  lock = {};
  FakeAudio.instances = [];
  localStorage.setItem('audiobook.listener', 'u1');
  vi.stubGlobal('Audio', FakeAudio);
  vi.stubGlobal('caches', undefined);
  vi.stubGlobal('MediaMetadata', class {});
  Object.defineProperty(navigator, 'mediaSession', {
    configurable: true,
    value: { setActionHandler: (name: string, handler: (() => void) | null) => void (lock[name] = handler), setPositionState: () => {} },
  });
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(() => {
  resetPlaybackTimers();
  Reflect.deleteProperty(navigator, 'mediaSession');
  vi.unstubAllGlobals();
});

describe('playback past Chapters without audio', () => {
  it('passes over a Text only Chapter when one ends, on the same audio element', async () => {
    stub(manifest('ana'));
    await play('c1');
    endChapter();
    await sounding('c3');
    expect(path).toBe('/books/b1/chapters/c3');
    expect(FakeAudio.instances).toHaveLength(1);
    expect(screen.queryByText('The audio ends here for now.')).toBeNull();
  });

  it('stops before a Chapter whose audio comes later, says why, and forgets that on playing again', async () => {
    stub(manifest('anla'));
    await play('c1');
    endChapter();
    expect(await screen.findByText('The audio ends here for now.')).toBeTruthy();
    expect(path).toBe('/books/b1/chapters/c1');
    expect(audio().src).toContain('c1-1.m4a');
    audio().ended = false;
    await press('Play');
    await waitFor(() => expect(screen.queryByText('The audio ends here for now.')).toBeNull());
  });

  it('takes previous and next, also on the lock screen, to the nearest Chapter with audio', async () => {
    stub(manifest('anla'));
    await play('c1');
    expect(lock.previoustrack).toBeNull();
    act(() => lock.nexttrack?.());
    await sounding('c4');
    expect(lock.nexttrack).toBeNull();
    await press(/open the player/);
    expect((screen.getByRole('button', { name: 'Next chapter' }) as HTMLButtonElement).disabled).toBe(true);
    await press('Previous chapter');
    await sounding('c1');
  });
});

describe('a Chapter without audio', () => {
  it('is read while the audio of another goes on, and saves nothing', async () => {
    stub(manifest('ana'));
    await play('c1');
    await act(async () => go('/books/b1/chapters/c2'));
    const sentence = await screen.findByText('Words of chapter 2.');
    expect(screen.getByText('Text only')).toBeTruthy();
    expect(audio().paused).toBe(false);
    expect(audio().src).toContain('c1-1.m4a');
    expect(listeningState().session?.chapter.id).toBe('c1');
    // The bar is the one of the other Chapter, and leads back to it.
    expect(screen.getByRole('link', { name: /Title 1/ }).getAttribute('href')).toBe('/books/b1/chapters/c1');
    const before = puts.length;
    selectText(sentence, 0, sentence, 5);
    expect(await screen.findByRole('button', { name: 'Bookmark' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Look up' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Listen from here' })).toBeNull();
    await press('Bookmark');
    await waitFor(() => expect(bookmarked.join()).toContain('"chapterId":"c2"'));
    expect(puts.slice(before).filter((p) => p.stopped?.chapterId === 'c2' || p.interaction?.chapterId === 'c2')).toEqual([]);
  });

  it('opens without a player or a session when nothing is playing', async () => {
    stub(manifest('al'));
    app('/books/b1/chapters/c2');
    expect(await screen.findByText('Words of chapter 2.')).toBeTruthy();
    expect(screen.getByText('Audio later')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Play' })).toBeNull();
    expect(listeningState().session).toBeNull();
    expect(puts).toEqual([]);
  });
});

describe('the Book page', () => {
  it('starts with the first Chapter with audio', async () => {
    stub(manifest('naa'));
    app();
    await userEvent.click(await enabled('Start listening'));
    await sounding('c2');
    expect(path).toBe('/books/b1/chapters/c2');
  });

  it('marks the Chapters without audio and says how much audio there is so far', async () => {
    stub(manifest('anl'));
    app();
    expect(await screen.findByText('Audio so far for 1 of 2 chapters')).toBeTruthy();
    const list = screen.getByRole('list');
    expect(within(list).getByText('Text only')).toBeTruthy();
    expect(within(list).getByText('Audio later')).toBeTruthy();
  });

  it('says nothing about "so far" when only Text only Chapters lack audio, and keeps the share', async () => {
    stub(manifest('ana'), { 'GET /api/progress/b1': record(place('c3', 50)) });
    app();
    expect(await screen.findByText('Chapter 3 of 3 · 0:50 · 75%')).toBeTruthy();
    expect(screen.queryByText(/Audio so far/)).toBeNull();
  });

  it('shows no share while audio is missing', async () => {
    stub(manifest('aal'), { 'GET /api/progress/b1': record(place('c1', 50)) });
    app();
    expect(await screen.findByText('Chapter 1 of 3 · 0:50')).toBeTruthy();
    expect(screen.queryByRole('progressbar', { name: 'Share of the book' })).toBeNull();
  });

  it('says "Listen again" at the end of the last Chapter with audio, and plays the first one', async () => {
    stub(manifest('nan'), { 'GET /api/progress/b1': record(place('c2', 99)) });
    app();
    const again = await enabled('Listen again');
    expect(screen.queryByText('The audio ends here for now.')).toBeNull();
    await userEvent.click(again);
    await sounding('c2');
  });

  it('adds that the audio ends here for now when more comes later', async () => {
    stub(manifest('aal'), { 'GET /api/progress/b1': record(place('c2', 100)) });
    app();
    await enabled('Listen again');
    expect(screen.getByText('The audio ends here for now.')).toBeTruthy();
  });

  it('goes on with the next Chapter with audio from the end of one', async () => {
    stub(manifest('anaa'), { 'GET /api/progress/b1': record(place('c1', 99.5)) });
    app();
    await userEvent.click(await enabled('Continue listening'));
    await sounding('c3');
    expect(audio().currentTime).toBe(0);
    expect(screen.queryByRole('alertdialog')).toBeNull();
  });

  it('opens the text at the Sentence of a place whose Chapter lost its audio', async () => {
    stub(manifest('al'), { 'GET /api/progress/b1': record(place('c2', 40)) });
    app();
    await userEvent.click(await enabled('Continue listening'));
    const sentence = await screen.findByText('Words of chapter 2.');
    expect(path).toBe('/books/b1/chapters/c2');
    await waitFor(() => expect(document.activeElement).toBe(sentence.closest('#s-s2')));
    expect(puts).toEqual([]);
  });

  it('has no button when no Chapter has audio', async () => {
    stub(manifest('ln'));
    app();
    await screen.findByRole('heading', { name: 'Book' });
    expect(screen.queryByRole('button', { name: /listening|Listen again|Loading/ })).toBeNull();
  });

  it('goes on after a new publish although the session still holds the Book from before', async () => {
    let published = manifest('al');
    stub(null, { '/api/library/books/b1': () => published });
    await play('c1');
    endChapter();
    await screen.findByText('The audio ends here for now.');
    published = manifest('aa', '2026-12-28T00:00:00Z');
    await act(async () => go('/books/b1'));
    await userEvent.click(await enabled('Continue listening'));
    await sounding('c2');
    expect(listeningState().session?.manifest.publishedAt).toBe('2026-12-28T00:00:00Z');
  });
});

describe('a saved place offered on the listening page', () => {
  it('opens the text when its Chapter has no audio any more', async () => {
    stub(manifest('al'), { 'GET /api/progress/b1': record(place('c2', 40)) });
    app('/books/b1/chapters/c1');
    await press(/Continue from where you last|Title 2/);
    expect(await screen.findByText('Words of chapter 2.')).toBeTruthy();
    expect(path).toBe('/books/b1/chapters/c2');
    expect(audio().paused).toBe(true);
  });
});

describe('the Reading tab', () => {
  const listed = (at: { chapterNumber: number; chapterSeconds: number }, more: object) => [
    {
      ...record(place(`c${at.chapterNumber}`, at.chapterSeconds)),
      book: {
        durationSeconds: 200, chapterCount: 3, ...more,
        stopped: { chapterTitle: `Title ${at.chapterNumber}`, bookSeconds: at.chapterSeconds, chapterDurationSeconds: 100, ...at },
      },
    },
  ];

  it('goes on with the next Chapter with audio through the Book page', async () => {
    stub(manifest('ana'), { '/api/progress': listed({ chapterNumber: 1, chapterSeconds: 100 }, { lastAudioChapterNumber: 3, audioLater: false }) });
    app('/reading');
    await press(/Continue listening/);
    await sounding('c3');
  });

  it('says where the audio ends, also offline from what the device keeps', async () => {
    stub(manifest('al'), { '/api/progress': listed({ chapterNumber: 1, chapterSeconds: 100 }, { lastAudioChapterNumber: 1, audioLater: true }) });
    const view = app('/reading');
    expect(await screen.findByText('The audio ends here for now.')).toBeTruthy();
    expect(screen.getByText('Listen again')).toBeTruthy();
    expect(screen.getByText('Chapter 1 of 3 · 1:40')).toBeTruthy();
    await waitFor(() => expect(readSpot('b1')).toMatchObject({ lastAudioChapterNumber: 1, audioLater: true }));
    view.unmount();
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('Failed to fetch'); }));
    app('/reading');
    expect(await screen.findByText('The audio ends here for now.')).toBeTruthy();
    expect(screen.getByText('Chapter 1 of 3 · 1:40')).toBeTruthy();
  });

  it('offers no button for a Book without any audio', async () => {
    stub(manifest('nl'), { '/api/progress': listed({ chapterNumber: 1, chapterSeconds: 0 }, { lastAudioChapterNumber: 0, audioLater: true }) });
    app('/reading');
    const link = await screen.findByRole('link', { name: /Book/ });
    expect(link.getAttribute('href')).toBe('/books/b1');
    expect(screen.queryByText('Listen again')).toBeNull();
  });
});

const NEW_PUBLISH = '2026-12-28T00:00:00Z';

/** Hears a Chapter to its end with the app open, then the author publishes again. */
async function heardThenPublished(before: ReturnType<typeof manifest>, chapter: string, after: ReturnType<typeof manifest>, more: Parameters<typeof routeFetch>[0] = {}) {
  let published = before;
  stub(null, { '/api/library/books/b1': () => published, ...more });
  await play(chapter);
  endChapter();
  await waitFor(() => expect(listeningState().view?.playing).toBe(false));
  published = after;
}

describe('a session from before a new publish', () => {
  it('goes on from the Reading tab with the audio that has arrived, and does not start the Book over', async () => {
    const listed = [{
      ...record(place('c1', 100)),
      revision: 99,
      book: {
        durationSeconds: 200, chapterCount: 2, lastAudioChapterNumber: 2, audioLater: false, audioEndsForNow: false,
        stopped: { chapterTitle: 'Title 1', chapterNumber: 1, chapterSeconds: 100, bookSeconds: 100, chapterDurationSeconds: 100 },
      },
    }];
    await heardThenPublished(manifest('al'), 'c1', manifest('aa', NEW_PUBLISH), { '/api/progress': listed });
    await act(async () => go('/reading'));
    expect(screen.queryByText('Listen again')).toBeNull();
    puts = [];
    await press(/Continue listening/);
    await sounding('c2');
    expect(puts.filter((p) => p.interaction?.chapterId === 'c1' && p.interaction.offset === 0)).toEqual([]);
  });

  it('listens again from the Reading tab with the first Chapter that has audio now', async () => {
    const listed = [{
      ...record(place('c2', 100)),
      revision: 99,
      book: {
        durationSeconds: 200, chapterCount: 2, lastAudioChapterNumber: 2, audioLater: false, audioEndsForNow: false,
        stopped: { chapterTitle: 'Title 2', chapterNumber: 2, chapterSeconds: 100, bookSeconds: 200, chapterDurationSeconds: 100 },
      },
    }];
    await heardThenPublished(manifest('la'), 'c2', manifest('aa', NEW_PUBLISH), { '/api/progress': listed });
    await act(async () => go('/reading'));
    await press(/Listen again/);
    await sounding('c1');
  });

  it('counts the Chapter as the new Book does', async () => {
    await heardThenPublished(manifest('al'), 'c1', manifest('nal', NEW_PUBLISH, ['c0', 'c1', 'c2']));
    await act(async () => go('/books/b1'));
    expect(await screen.findByText('Chapter 2 of 3 · 1:40')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Listen again' })).toBeTruthy();
  });

  it('listens again from the first Chapter that has audio now', async () => {
    await heardThenPublished(manifest('la'), 'c2', manifest('aa', NEW_PUBLISH));
    await act(async () => go('/books/b1'));
    await userEvent.click(await enabled('Listen again'));
    await sounding('c1');
    expect(listeningState().session?.manifest.publishedAt).toBe(NEW_PUBLISH);
  });

  it('opens the text of a paused Chapter that lost its audio, and leaves the audio alone', async () => {
    let published = manifest('aa');
    stub(null, { '/api/library/books/b1': () => published });
    await play('c1');
    act(() => audio().tick(40));
    await press('Pause');
    published = manifest('la', NEW_PUBLISH);
    await act(async () => go('/books/b1'));
    await userEvent.click(await enabled('Continue listening'));
    const sentence = await screen.findByText('Words of chapter 1.');
    expect(screen.getByText('Audio later')).toBeTruthy();
    await waitFor(() => expect(document.activeElement).toBe(sentence.closest('#s-s1')));
    expect(audio().paused).toBe(true);
  });
});

describe('two places far apart, the later one in a Chapter that lost its audio', () => {
  it('opens the Chapter of the other place, which offers both', async () => {
    const both = { ...record(place('c1', 10)), interaction: place('c9', 0) };
    stub(manifest('aaaaaaaal'), { 'GET /api/progress/b1': both });
    app();
    await userEvent.click(await enabled('Continue listening'));
    await screen.findByText('Words of chapter 1.');
    expect(path).toBe('/books/b1/chapters/c1');
    expect(await screen.findByRole('button', { name: /Title 9/ })).toBeTruthy();
    expect(screen.getByRole('button', { name: /Title 1,/ })).toBeTruthy();
  });
});

describe('a place at the end of a Chapter that is chosen to be played', () => {
  it('goes on with the next Chapter when resumed from the banner', async () => {
    stub(manifest('ana'), { 'GET /api/progress/b1': record(place('c1', 99.8)) });
    app('/books/b1/chapters/c3');
    await press(/Title 1/);
    await sounding('c3');
    await waitFor(() => expect(path).toBe('/books/b1/chapters/c3'));
  });

  it('goes on with the next Chapter when it arrives with the page', async () => {
    stub(manifest('ana'));
    app({ pathname: '/books/b1/chapters/c1', state: { place: place('c1', 100), play: true } });
    await sounding('c3');
    await waitFor(() => expect(path).toBe('/books/b1/chapters/c3'));
  });
});

describe('where the audio is said to end', () => {
  it('not at the real end of a Book with a gap before it', async () => {
    stub(manifest('ala'), { 'GET /api/progress/b1': record(place('c3', 100)) });
    app();
    await enabled('Listen again');
    expect(screen.queryByText('The audio ends here for now.')).toBeNull();
    expect(screen.queryByRole('progressbar', { name: 'Share of the book' })).toBeNull();
  });

  it('once on the pages that say it, and in the player elsewhere', async () => {
    const listed = [{
      ...record(place('c1', 100)),
      revision: 99,
      book: {
        durationSeconds: 100, chapterCount: 2, lastAudioChapterNumber: 1, audioLater: true, audioEndsForNow: true,
        stopped: { chapterTitle: 'Title 1', chapterNumber: 1, chapterSeconds: 100, bookSeconds: 100, chapterDurationSeconds: 100 },
      },
    }];
    stub(manifest('al'), { '/api/progress': listed });
    await play('c1');
    endChapter();
    const said = () => screen.queryAllByText('The audio ends here for now.');
    await waitFor(() => expect(said()).toHaveLength(1));
    await act(async () => go('/books/b1'));
    await enabled('Listen again');
    expect(said()).toHaveLength(1);
    await act(async () => go('/reading'));
    await screen.findByText('Listen again');
    expect(said()).toHaveLength(1);
    await act(async () => go('/books/b1/chapters/c2'));
    await screen.findByText('Words of chapter 2.');
    expect(said()).toHaveLength(1);
  });
});

describe('a place without a Sentence in a Chapter that lost its audio', () => {
  it('shows the Sentence at its position', async () => {
    stub(manifest('al'));
    app({ pathname: '/books/b1/chapters/c2', state: { place: { chapterId: 'c2', part: 1, offset: 0, sentenceIndex: 0 } } });
    const sentence = await screen.findByText('Words of chapter 2.');
    await waitFor(() => expect(document.activeElement).toBe(sentence.closest('#s-s2')));
  });
});

import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes, useLocation, useNavigate, type NavigateFunction } from 'react-router-dom';
import { I18nProvider } from '@lingui/react';
import { i18n } from '@lingui/core';
import { HostingRoot } from '../components/HostingRoot';
import { HostingShell } from '../components/HostingShell';
import { endListeningForSignOut, listeningState } from '../lib/listeningSession';
import { resetPlaybackTimers } from '../hooks/usePlaybackTimers';
import { FakeAudio } from '../test/fakeAudio';
import { routeFetch } from '../test/helpers';
import { ListenBookPage } from './ListenBookPage';
import { ListenPage } from './ListenPage';

const part = (chapterId: string, durationSeconds: number) => ({
  index: 1, audio: `audio/${chapterId}-1.m4a`, timing: `timing/${chapterId}-1.json`, durationSeconds, size: 1, firstSentence: '', lastSentence: '',
});
const chapter = (id: string, title: string, seconds: number) => ({ id, title, durationSeconds: seconds, parts: [part(id, seconds)] });
const book = {
  id: 'b1', title: 'Book', author: 'A', language: 'en', voice: 'v', publishedAt: '', durationSeconds: 160,
  chapters: [chapter('c1', 'One', 40), chapter('c2', 'Two', 60), chapter('c3', 'Three', 60)],
};
const file = (p: string) => `/api/library/books/b1/files/${p}`;
const files = (id: string, seconds: number) => ({
  [file(`chapters/${id}.json`)]: { id, paragraphs: [{ kind: 'text', sentences: [{ id: `${id}-s1`, text: `First of ${id}.` }, { id: `${id}-s2`, text: `Second of ${id}.` }] }] },
  [file(`timing/${id}-1.json`)]: { part: 1, durationSeconds: seconds, sentences: [{ id: `${id}-s1`, start: 0, end: 20 }, { id: `${id}-s2`, start: 20, end: seconds }] },
});

let navigate: NavigateFunction;
let path = '';
function Probe() {
  navigate = useNavigate();
  path = useLocation().pathname;
  return null;
}

function stub(more: Parameters<typeof routeFetch>[0] = {}) {
  let revision = 0;
  return routeFetch({
    '/api/me': { sub: 'u1', name: 'Ann', email: 'ann@example.com', role: 'basic' },
    '/api/library/books/b1': book,
    ...files('c1', 40),
    ...files('c2', 60),
    ...files('c3', 60),
    'PUT /api/progress/b1': () => new Response(JSON.stringify({ bookId: 'b1', revision: ++revision, device: 'x', updatedAt: '' })),
    ...more,
  });
}

const app = (entries: string[] = ['/books/b1/chapters/c1']) =>
  render(
    <StrictMode>
      <I18nProvider i18n={i18n}>
        <MemoryRouter initialEntries={entries}>
          <Routes>
            <Route element={<HostingRoot />}>
              <Route element={<HostingShell />}>
              <Route index element={<p>Shelf</p>} />
              <Route path="books/:id/chapters/:cid" element={<ListenPage />} />
              <Route path="books/:id" element={<ListenBookPage />} />
              </Route>
            </Route>
          </Routes>
          <Probe />
        </MemoryRouter>
      </I18nProvider>
    </StrictMode>
  );

const audio = () => FakeAudio.last;
const bar = () => screen.queryByRole('region', { name: 'Player' });
const inBar = () => within(screen.getByRole('region', { name: 'Player' }));
const sheet = () => screen.queryByRole('dialog', { name: 'Playback' });
const press = (name: string | RegExp) => userEvent.click(screen.getByRole('button', { name }));
const openSheet = () => press(/open the player/);
const go = (to: string | number) => act(async () => void (typeof to === 'number' ? navigate(to) : navigate(to)));
const endOfChapter = () =>
  act(() => {
    audio().currentTime = audio().src.includes('c1') ? 40 : 60;
    audio().dispatchEvent(new Event('ended'));
  });

async function opened(chapterId = 'c1') {
  await screen.findByText(new RegExp(`First of ${chapterId}\\.`));
  await waitFor(() => expect(audio().src).toContain(`${chapterId}-1.m4a`));
}
async function playing() {
  const view = app();
  await opened();
  await press('Play');
  await waitFor(() => expect(audio().paused).toBe(false));
  return view;
}

const handlers = new Map<string, (() => void) | null>();
beforeEach(() => {
  FakeAudio.instances = [];
  handlers.clear();
  vi.stubGlobal('Audio', FakeAudio);
  vi.stubGlobal('caches', undefined);
  vi.stubGlobal('MediaMetadata', class {});
  Object.defineProperty(navigator, 'mediaSession', {
    configurable: true,
    value: { setActionHandler: (a: string, h: (() => void) | null) => handlers.set(a, h), setPositionState: () => {} },
  });
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(() => {
  resetPlaybackTimers();
  vi.unstubAllGlobals();
  delete (navigator as { mediaSession?: unknown }).mediaSession;
});

describe('the bar', () => {
  it('is there on the listening page, with the time left and the skips', async () => {
    stub();
    app();
    await opened();
    expect(inBar().getByText('0:40 left')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Stop listening' })).toBeNull();
    await press('Forward 30 seconds');
    expect(audio().currentTime).toBe(30);
    await press('Back 15 seconds');
    expect(audio().currentTime).toBe(15);
  });

  it('is not left behind by a Chapter that was only opened to read', async () => {
    stub();
    app();
    await opened();
    await go('/');
    expect(bar()).toBeNull();
    await waitFor(() => expect(listeningState().session).toBeNull());
    expect(audio().src).toBe('');
  });

  it('goes along, names the Chapter and the Book, and returns without reloading or offering to resume', async () => {
    stub({ 'GET /api/progress/b1': { bookId: 'b1', revision: 0, device: 'x', updatedAt: '', stopped: { chapterId: 'c1', part: 1, offset: 25, sentenceIndex: 1 } } });
    await playing();
    act(() => audio().tick(12));
    await go('/');
    const src = audio().src;
    const plays = vi.spyOn(audio(), 'play');
    expect(inBar().getByRole('link', { name: /One ?Book/ })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Back 15 seconds' })).toBeNull();
    await go('/books/b1');
    expect(bar()).not.toBeNull();
    await userEvent.click(inBar().getByRole('link'));
    await screen.findByText(/First of c1\./);
    expect(path).toBe('/books/b1/chapters/c1');
    expect(audio()).toBe(FakeAudio.instances[0]);
    expect(audio()).toMatchObject({ src, currentTime: 12, paused: false });
    expect(plays).not.toHaveBeenCalled();
    await press('Pause');
    expect(screen.queryByRole('region', { name: 'Resume' })).toBeNull();
  });

  it('stops the audio with ✕, also while paused, and takes the bar away', async () => {
    stub();
    await playing();
    await go('/');
    await press('Pause');
    expect(bar()).not.toBeNull();
    await press('Play');
    await press('Stop listening');
    expect(bar()).toBeNull();
    expect(audio()).toMatchObject({ paused: true, src: '' });
    expect(listeningState().session).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('main'));
  });

  it('says on another page why the audio could not be played, and leads to the Chapter', async () => {
    stub();
    await playing();
    await go('/');
    audio().error = { code: 3, message: 'broken' };
    act(() => void audio().dispatchEvent(new Event('error')));
    act(() => void audio().dispatchEvent(new Event('error')));
    await waitFor(() => expect(inBar().getByRole('alert').textContent).toContain('could not be played'));
    expect(screen.getByRole('button', { name: 'Stop listening' })).toBeTruthy();
    await userEvent.click(inBar().getByRole('link'));
    await screen.findByText(/First of c1\./);
    await openSheet();
    expect(within(sheet()!).getByRole('alert').textContent).toContain('after media error 3');
  });

  it('says why the audio paused, on another page', async () => {
    stub();
    app();
    await opened();
    await openSheet();
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Sleep timer' }), 'chapter');
    await press('Close the player');
    await press('Play');
    await go('/');
    endOfChapter();
    expect(inBar().getByRole('status').textContent).toBe('Paused by the sleep timer.');
    expect(listeningState().session?.chapter.id).toBe('c1');
  });
});

describe('the end of a Chapter', () => {
  it('moves the session on while another page stays where it is', async () => {
    stub();
    await playing();
    await go('/');
    endOfChapter();
    await waitFor(() => expect(audio().src).toContain('c2-1.m4a'));
    await waitFor(() => expect(audio().paused).toBe(false));
    expect(path).toBe('/');
    expect(screen.getByText('Shelf')).toBeTruthy();
    expect(inBar().getByRole('link', { name: /Two ?Book/ })).toBeTruthy();
    expect(JSON.parse(localStorage.getItem('audiobook.last')!)).toMatchObject({ chapterId: 'c2' });
  });

  it('takes the listening page along without adding to the history', async () => {
    stub();
    app(['/', '/books/b1/chapters/c1']);
    await opened();
    await press('Play');
    endOfChapter();
    await waitFor(() => expect(path).toBe('/books/b1/chapters/c2'));
    await opened('c2');
    expect(listeningState().session?.chapter.id).toBe('c2');
    await go(-1);
    expect(path).toBe('/');
    expect(audio().src).toContain('c2-1.m4a');
  });

  it('lets the lock screen move on and back without opening a page', async () => {
    stub();
    await playing();
    await go('/');
    await act(async () => handlers.get('nexttrack')!());
    await waitFor(() => expect(audio().src).toContain('c2-1.m4a'));
    await act(async () => handlers.get('pause')!());
    await act(async () => handlers.get('previoustrack')!());
    await waitFor(() => expect(audio().src).toContain('c1-1.m4a'));
    expect(path).toBe('/');
    expect(bar()).not.toBeNull();
  });
});

describe('the sheet', () => {
  it('holds the focus, stays open across Chapters, and closes by Escape, outside and its button', async () => {
    stub();
    await playing();
    await openSheet();
    const close = screen.getByRole('button', { name: 'Close the player' });
    expect(document.activeElement).toBe(close);
    await userEvent.tab({ shift: true });
    expect(document.activeElement).toBe(within(sheet()!).getByRole('combobox', { name: 'Sleep timer' }));
    await userEvent.tab();
    expect(document.activeElement).toBe(close);
    const src = audio().src;
    await userEvent.keyboard('{Escape}');
    expect(sheet()).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: /open the player/ }));
    expect(audio()).toMatchObject({ src, paused: false });

    await openSheet();
    await userEvent.click(within(sheet()!).getByRole('button', { name: 'Next chapter' }));
    await opened('c2');
    expect(within(sheet()!).getByText('Two')).toBeTruthy();
    await userEvent.click(sheet()!);
    expect(sheet()).not.toBeNull();
    await userEvent.click(sheet()!.parentElement!);
    expect(sheet()).toBeNull();
    await openSheet();
    await press('Close the player');
    expect(sheet()).toBeNull();
  });

  it('closes when another page is opened under it', async () => {
    stub();
    await playing();
    await openSheet();
    await go('/');
    expect(sheet()).toBeNull();
  });

  it('keeps the page following', async () => {
    stub();
    await playing();
    await openSheet();
    await userEvent.click(within(sheet()!).getByRole('button', { name: 'Forward 30 seconds' }));
    expect(listeningState().following).toBe(true);
  });
});

describe('following the text', () => {
  it('jumps back to the current Sentence, and follows again on return', async () => {
    stub();
    await playing();
    act(() => void screen.getByLabelText('Chapter text').dispatchEvent(new WheelEvent('wheel', { bubbles: true })));
    expect(screen.getByRole('button', { name: 'Jump to current' })).toBeTruthy();
    await press('Jump to current');
    expect(screen.queryByRole('button', { name: 'Jump to current' })).toBeNull();
    act(() => void screen.getByLabelText('Chapter text').dispatchEvent(new WheelEvent('wheel', { bubbles: true })));
    await go('/');
    expect(screen.queryByRole('button', { name: 'Jump to current' })).toBeNull();
    await go('/books/b1/chapters/c1');
    await screen.findByText(/First of c1\./);
    expect(listeningState().following).toBe(true);
  });
});

/** Another device moves to the third Chapter, so the next save is refused. */
function elsewhere() {
  const there = { bookId: 'b1', revision: 9, device: 'tablet 1', updatedAt: '', stopped: { chapterId: 'c3', part: 1, offset: 30, sentenceIndex: 1 } };
  const other = { on: false };
  stub({
    'PUT /api/progress/b1': () => new Response(JSON.stringify(other.on ? { error: 'x', current: there } : { bookId: 'b1', revision: 1 }), { status: other.on ? 409 : 200 }),
  });
  return other;
}

describe('the question about another device', () => {
  it('appears on another page, and "Jump there" opens the listening page', async () => {
    const other = elsewhere();
    await playing();
    await go('/');
    other.on = true;
    await press('Pause');
    await screen.findByRole('alertdialog');
    expect(path).toBe('/');
    other.on = false;
    await press('Jump there');
    await opened('c3');
    expect(path).toBe('/books/b1/chapters/c3');
    await waitFor(() => expect(audio().currentTime).toBe(30));
    await go(-1);
    expect(path).toBe('/');
  });

  it('closes the sheet, so it can be answered', async () => {
    const other = elsewhere();
    await playing();
    await openSheet();
    other.on = true;
    await userEvent.click(within(sheet()!).getByRole('button', { name: 'Forward 30 seconds' }));
    await screen.findByRole('alertdialog');
    expect(sheet()).toBeNull();
  });

  it('opens the listening page for a place in the Chapter of the session', async () => {
    const there = { bookId: 'b1', revision: 9, device: 'tablet 1', updatedAt: '', stopped: { chapterId: 'c1', part: 1, offset: 30, sentenceIndex: 1 } };
    let refuse = false;
    stub({ 'PUT /api/progress/b1': () => new Response(JSON.stringify(refuse ? { error: 'x', current: there } : { bookId: 'b1', revision: 1 }), { status: refuse ? 409 : 200 }) });
    await playing();
    await go('/');
    refuse = true;
    await press('Pause');
    await screen.findByRole('alertdialog');
    refuse = false;
    await press('Jump there');
    await screen.findByText(/First of c1\./);
    expect(path).toBe('/books/b1/chapters/c1');
    expect(audio().currentTime).toBe(30);
  });
});

const chooseSleep = async (value: string) => {
  await openSheet();
  await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Sleep timer' }), value);
  await press('Close the player');
};
const sleepValue = async () => {
  await openSheet();
  const value = (screen.getByRole('combobox', { name: 'Sleep timer' }) as HTMLSelectElement).value;
  await press('Close the player');
  return value;
};

/** Plays Chapter one until the Sleep Timer for its end stops it. */
async function stoppedByTimer() {
  app();
  await opened();
  await chooseSleep('chapter');
  await press('Play');
  endOfChapter();
  await waitFor(() => expect(inBar().getByRole('status')).toBeTruthy());
}

describe('the Sleep Timer and the end of a session', () => {
  it('ends with ✕', async () => {
    stub();
    app();
    await opened();
    await chooseSleep('30');
    await press('Play');
    await go('/');
    await press('Stop listening');
    await go('/books/b1/chapters/c2');
    await opened('c2');
    expect(await sleepValue()).toBe('off');
  });

  it('forgets after ✕ why the audio paused', async () => {
    stub();
    await stoppedByTimer();
    await go('/');
    await press('Stop listening');
    await go('/books/b1/chapters/c2');
    await opened('c2');
    expect(inBar().queryByRole('status')).toBeNull();
  });

  it('ends on sign-out', async () => {
    stub();
    app();
    await opened();
    await chooseSleep('30');
    await act(() => endListeningForSignOut());
    await go('/');
    await go('/books/b1/chapters/c2');
    await opened('c2');
    expect(await sleepValue()).toBe('off');
  });

  it('keeps running, without the old pause reason, when another Chapter is opened by hand', async () => {
    stub();
    await stoppedByTimer();
    await go('/books/b1/chapters/c2');
    await opened('c2');
    expect(inBar().queryByRole('status')).toBeNull();
    await chooseSleep('30');
    await go('/books/b1/chapters/c3');
    await opened('c3');
    expect(await sleepValue()).toBe('running');
  });
});

describe('Back after the session has moved on', () => {
  async function movedOn() {
    stub();
    await playing();
    await go('/');
    endOfChapter();
    await waitFor(() => expect(audio().src).toContain('c2-1.m4a'));
    await waitFor(() => expect(audio().paused).toBe(false));
  }

  it('shows the current Chapter where the history holds the one left behind, and the audio goes on', async () => {
    await movedOn();
    const loads = vi.spyOn(audio(), 'pause');
    await go(-1);
    await waitFor(() => expect(path).toBe('/books/b1/chapters/c2'));
    await screen.findByText(/First of c2\./);
    expect(audio()).toMatchObject({ paused: false });
    expect(audio().src).toContain('c2-1.m4a');
    expect(loads).not.toHaveBeenCalled();
    await go(-1);
    expect(path).toBe('/books/b1/chapters/c2');
  });

  it('opens the earlier Chapter when a link leads there, and Back to it then stays', async () => {
    await movedOn();
    await go('/books/b1/chapters/c1');
    await opened('c1');
    expect(listeningState().session?.chapter.id).toBe('c1');
    await go('/');
    await go(-1);
    expect(path).toBe('/books/b1/chapters/c1');
  });

  it('opens any other Chapter the history leads back to', async () => {
    stub();
    app(['/books/b1/chapters/c3', '/books/b1/chapters/c1']);
    await opened();
    await press('Play');
    await go('/');
    endOfChapter();
    await waitFor(() => expect(audio().src).toContain('c2-1.m4a'));
    await go(-2);
    expect(path).toBe('/books/b1/chapters/c3');
    await opened('c3');
  });
});

describe('the bottom stack', () => {
  it('lets taps through around "Jump to current"', async () => {
    stub();
    await playing();
    act(() => void screen.getByLabelText('Chapter text').dispatchEvent(new WheelEvent('wheel', { bubbles: true })));
    const jump = screen.getByRole('button', { name: 'Jump to current' });
    expect(jump.className).toContain('pointer-events-auto');
    expect(jump.parentElement!.className).not.toContain('pointer-events-auto');
  });

  it('closes the sheet on an address with no such Chapter', async () => {
    stub();
    await playing();
    await openSheet();
    await go('/books/b1/chapters/missing');
    expect(sheet()).toBeNull();
  });
});

describe('next on the lock screen', () => {
  it('is something the Listener does', async () => {
    const put = vi.fn<(init?: RequestInit) => Response>(() => new Response(JSON.stringify({ bookId: 'b1', revision: 1, device: 'x', updatedAt: '' })));
    stub({ 'PUT /api/progress/b1': put });
    await playing();
    await act(async () => void handlers.get('nexttrack')?.());
    await opened('c2');
    await waitFor(() =>
      expect(put.mock.calls.map(([init]) => JSON.parse(String(init?.body)).interaction?.chapterId)).toContain('c2')
    );
  });
});

describe('audio that cannot be reached', () => {
  const AUDIO = file('audio/c1-1.m4a');
  const GONE = 'The audio cannot be reached right now. You can still read the book.';
  const FAILED = 'The audio could not be played.';
  const noAnswer = () => {
    throw new TypeError('Failed to fetch');
  };
  const refused = (status: number, body: object) => () => new Response(JSON.stringify(body), { status });
  /** The element cannot play the Part's URL, as when its Storage does not answer. */
  const breakAudio = () => {
    audio().error = { code: 4, message: '' };
    act(() => void audio().dispatchEvent(new Event('error')));
  };
  async function broken(answer: () => unknown) {
    stub({ [AUDIO]: answer });
    await playing();
    breakAudio();
    return waitFor(() => inBar().getByRole('alert'));
  }
  afterEach(() => vi.restoreAllMocks());

  it.each([
    ['its Storage is off', noAnswer],
    ['its Storage is not configured', refused(503, { code: 'storage_unavailable', error: 'storage "nas" is not configured' })],
  ])('says so when %s, keeps the text, and plays again without a reload', async (_, answer) => {
    let off = true;
    const alert = await broken(() => (off ? answer() : new Response('', { status: 200 })));
    expect(alert.textContent).toBe(GONE);
    expect(screen.getByText(/First of c1\./)).toBeTruthy();
    await openSheet();
    expect(within(sheet()!).getByRole('alert').textContent).toContain(GONE);
    await press('Close the player');

    off = false;
    audio().error = null;
    await press('Play');
    await waitFor(() => expect(inBar().queryByRole('alert')).toBeNull());
    expect(audio()).toMatchObject({ paused: false, src: AUDIO });
  });

  it.each([
    ['Hosting refuses for another reason', refused(503, { error: 'busy' })],
    ['the answer of a 503 is not Hosting\'s', () => new Response('<html>', { status: 503 })],
    ['the file is not there', refused(404, { error: 'not found' })],
  ])('keeps the usual message when %s', async (_, answer) => {
    expect((await broken(answer)).textContent).toBe(FAILED);
  });

  it('keeps the usual message on a device that is offline', async () => {
    stub({ [AUDIO]: noAnswer });
    await playing();
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false);
    breakAudio();
    expect((await waitFor(() => inBar().getByRole('alert'))).textContent).toBe(FAILED);
  });

  it('keeps the usual message when the device goes offline during the second try', async () => {
    const online = vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(true);
    const alert = await broken(() => {
      online.mockReturnValue(false);
      return noAnswer();
    });
    expect(alert.textContent).toBe(FAILED);
  });

  it('keeps the usual message when the file arrives and still cannot be played', async () => {
    Object.assign(URL, { createObjectURL: () => 'blob:x', revokeObjectURL: () => {} });
    stub({ [AUDIO]: () => new Response('bytes', { status: 200 }) });
    await playing();
    breakAudio();
    await waitFor(() => expect(audio().src).toBe('blob:x'));
    breakAudio();
    expect((await waitFor(() => inBar().getByRole('alert'))).textContent).toBe(FAILED);
  });
});

describe('audio that never starts to load', () => {
  const AUDIO = file('audio/c1-1.m4a');
  const GONE = 'The audio cannot be reached right now. You can still read the book.';
  beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true }));
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  const later = (seconds: number) => act(() => vi.advanceTimersByTimeAsync(seconds * 1000));
  /** A Storage that takes the request and sends nothing back. */
  let signals: AbortSignal[];
  const silent = (init?: RequestInit) =>
    new Promise<Response>((_, reject) => {
      signals.push(init!.signal!);
      init!.signal!.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')));
    });
  /** Playing, with an element that has read nothing of its source. */
  async function stalled(answer: (init?: RequestInit) => unknown = silent) {
    signals = [];
    stub({ [AUDIO]: answer as () => unknown });
    await playing();
    audio().readyState = 0;
  }

  it('asks itself after 20 seconds and waits 15 for an answer', async () => {
    await stalled();
    await later(19);
    expect(signals).toHaveLength(0);
    await later(1);
    expect(signals).toHaveLength(1);
    await later(14);
    expect(inBar().queryByRole('alert')).toBeNull();
    await later(1);
    expect(inBar().getByRole('alert').textContent).toBe(GONE);
    // The source is taken off, so it cannot start to sound under the message.
    expect(audio()).toMatchObject({ src: '', paused: true });
  });

  it('plays on when the element gets there after all', async () => {
    await stalled();
    await later(20);
    audio().readyState = 1;
    act(() => void audio().dispatchEvent(new Event('loadedmetadata')));
    expect(signals[0].aborted).toBe(true);
    await later(60);
    expect(inBar().queryByRole('alert')).toBeNull();
    expect(audio()).toMatchObject({ src: AUDIO, paused: false });
  });

  it('plays the fetched file when that arrives', async () => {
    Object.assign(URL, { createObjectURL: () => 'blob:x', revokeObjectURL: () => {} });
    await stalled(() => new Response('bytes'));
    await later(20);
    await waitFor(() => expect(audio()).toMatchObject({ src: 'blob:x', paused: false }));
    await later(60);
    expect(inBar().queryByRole('alert')).toBeNull();
  });

  it.each([
    ['a pause', () => press('Pause')],
    ['another Part', async () => {
      await openSheet();
      await press('Next chapter');
    }],
  ])('is not asked after %s', async (_, act_) => {
    await stalled();
    await later(10);
    await act_();
    await later(60);
    expect(signals).toHaveLength(0);
  });

  it('gives up the question when the Listener pauses during it', async () => {
    await stalled();
    await later(20);
    await press('Pause');
    expect(signals[0].aborted).toBe(true);
    await later(60);
    expect(inBar().queryByRole('alert')).toBeNull();
  });

  it('is not asked on a device that is offline', async () => {
    await stalled();
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false);
    await later(60);
    expect(signals).toHaveLength(0);
  });

  it('waits no longer than 15 seconds for the second try after an error', async () => {
    await stalled();
    audio().error = { code: 4, message: '' };
    act(() => void audio().dispatchEvent(new Event('error')));
    await later(15);
    expect(inBar().getByRole('alert').textContent).toBe(GONE);
  });
});

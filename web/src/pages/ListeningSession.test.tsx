import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, renderHook, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes, useNavigate, type NavigateFunction } from 'react-router-dom';
import { I18nProvider } from '@lingui/react';
import { i18n } from '@lingui/core';
import type { ChapterRef, PublishedManifest } from '../api/library';
import { HostingRoot } from '../components/HostingRoot';
import { HostingShell } from '../components/HostingShell';
import { useProgress } from '../hooks/useProgress';
import { listeningState, SIGN_OUT_WAIT_MS } from '../lib/listeningSession';
import { OPEN_WAIT_MS, readPending, readRevision } from '../lib/progress';
import { FakeAudio } from '../test/fakeAudio';
import { routeFetch } from '../test/helpers';
import { listenFrom } from '../test/selectText';
import { ListenBookPage } from './ListenBookPage';
import { ListenPage } from './ListenPage';
import { ReaderSettingsPage } from './ReaderSettingsPage';

const renders = vi.hoisted(() => ({ nav: 0, reader: 0 }));
vi.mock('../components/BottomNav', () => ({
  BottomNav: () => {
    renders.nav++; // drawn again only when the shell is
    return null;
  },
}));
vi.mock('../components/Reader', async (original) => {
  const { Reader } = await original<typeof import('../components/Reader')>();
  return {
    Reader: (props: Parameters<typeof Reader>[0]) => {
      renders.reader++; // drawn again only when the page is
      return <Reader {...props} />;
    },
  };
});

const part = (chapterId: string, index: number, durationSeconds: number) => ({
  index, audio: `audio/${chapterId}-${index}.m4a`, timing: `timing/${chapterId}-${index}.json`, durationSeconds, size: 1, firstSentence: '', lastSentence: '',
});
const book = {
  id: 'b1', title: 'Book', author: 'A', language: 'en', voice: 'v', publishedAt: '', durationSeconds: 100,
  chapters: [
    { id: 'c1', title: 'One', durationSeconds: 40, parts: [part('c1', 1, 40)] },
    { id: 'c2', title: 'Two', durationSeconds: 60, parts: [part('c2', 1, 60)] },
  ],
};
const file = (p: string) => `/api/library/books/b1/files/${p}`;
const chapterFiles = (id: string, seconds: number) => ({
  [file(`chapters/${id}.json`)]: { id, paragraphs: [{ kind: 'text', sentences: [{ id: `${id}-s1`, text: `First of ${id}.` }, { id: `${id}-s2`, text: `Second of ${id}.` }] }] },
  [file(`timing/${id}-1.json`)]: { part: 1, durationSeconds: seconds, sentences: [{ id: `${id}-s1`, start: 0, end: 20 }, { id: `${id}-s2`, start: 20, end: seconds }] },
});

interface Sent {
  stopped?: { chapterId: string; offset: number };
  interaction?: { chapterId: string; offset: number };
}
/** The requests in the order they were made: saved places and the sign-out. */
let requests: (Sent | 'logout')[] = [];
const places = () => requests.filter((r): r is Sent => r !== 'logout');

type Save = () => Response | Promise<Response>;
let revision = 0;
const accepted: Save = () => new Response(JSON.stringify({ bookId: 'b1', revision: ++revision, device: 'x', updatedAt: '' }));

/** Goes where the browser's history would, as no link in the app does. */
let navigate: NavigateFunction;
function Navigator() {
  navigate = useNavigate();
  return null;
}

function stub(save: Save = accepted, more: Parameters<typeof routeFetch>[0] = {}) {
  return routeFetch({
    '/api/me': { sub: 'u1', name: 'Ann', email: 'ann@example.com', role: 'basic' },
    '/api/library/books/b1': book,
    ...chapterFiles('c1', 40),
    ...chapterFiles('c2', 60),
    'PUT /api/progress/b1': (init?: RequestInit) => {
      requests.push(JSON.parse(String(init?.body)) as Sent);
      return save();
    },
    'POST /auth/logout': () => {
      requests.push('logout');
      return 204;
    },
    ...more,
  });
}

const app = () =>
  render(
    <StrictMode>
      <I18nProvider i18n={i18n}>
        <MemoryRouter initialEntries={['/books/b1/chapters/c1']}>
          <Routes>
            <Route element={<HostingRoot />}>
              <Route element={<HostingShell />}>
              <Route path="books/:id/chapters/:cid" element={<><ListenPage /><ReaderSettingsPage locale="en" onLocaleChange={() => {}} /><Navigator /></>} />
              <Route path="books/:id" element={<ListenBookPage />} />
              </Route>
            </Route>
          </Routes>
        </MemoryRouter>
      </I18nProvider>
    </StrictMode>
  );

const audio = () => FakeAudio.last;

/** Opens the first Chapter, plays it, and moves to 12 seconds. */
async function playing() {
  app();
  await screen.findByText(/First of c1\./);
  await waitFor(() => expect(audio().src).toContain('c1-1.m4a'));
  await userEvent.click(screen.getByRole('button', { name: 'Play' }));
  await waitFor(() => expect(places()).toHaveLength(1));
  act(() => audio().tick(12));
  requests = [];
}
const leavePage = () => userEvent.click(screen.getByRole('link', { name: '← Chapters' }));
const stoppedIn = (chapterId: string) => places().filter((p) => p.stopped?.chapterId === chapterId && !p.interaction);
const openSheet = () => userEvent.click(screen.getByRole('button', { name: /open the player/ }));
/** Leaves the page, where the session goes on, and closes it from the bar. */
async function close() {
  await leavePage();
  await userEvent.click(await screen.findByRole('button', { name: 'Stop listening' }));
}

beforeEach(() => {
  requests = [];
  revision = 0;
  renders.nav = renders.reader = 0;
  FakeAudio.instances = [];
  vi.stubGlobal('Audio', FakeAudio);
  vi.stubGlobal('caches', undefined);
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(() => {
  FakeAudio.ios = false;
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('the place when the Listening Session ends', () => {
  it('saves where the audio is, once, when it is closed while playing', async () => {
    stub();
    await playing();
    await leavePage();
    audio().currentTime = 13; // moved on since the last event
    await userEvent.click(await screen.findByRole('button', { name: 'Stop listening' }));
    expect(listeningState().session).toBeNull();
    expect(audio().paused).toBe(true);
    expect(audio().src).toBe('');
    await act(async () => {});
    expect(places()).toHaveLength(1);
    expect(places()[0]).toMatchObject({ stopped: { chapterId: 'c1', offset: 13 }, interaction: { chapterId: 'c1', offset: 13 } });
  });

  it('counts closing as an interaction when the audio was paused', async () => {
    stub();
    await playing();
    await userEvent.click(screen.getByRole('button', { name: 'Pause' }));
    await waitFor(() => expect(places().length).toBeGreaterThan(0));
    await act(async () => {});
    requests = [];
    await close();
    expect(listeningState().session).toBeNull();
    await act(async () => {});
    expect(places()).toHaveLength(1);
    expect(places()[0].interaction).toMatchObject({ chapterId: 'c1', offset: 12 });
  });

  it('saves the old Chapter once when another one is opened, and does not reopen it', async () => {
    stub();
    await playing();
    await openSheet();
    await userEvent.click(screen.getByRole('button', { name: 'Next chapter' }));
    await waitFor(() => expect(audio().src).toContain('c2-1.m4a'));
    await waitFor(() => expect(audio().paused).toBe(false));
    await waitFor(() => expect(places().some((p) => p.interaction?.chapterId === 'c2')).toBe(true));
    expect(stoppedIn('c1')).toHaveLength(1);
    expect(stoppedIn('c1')[0].stopped).toMatchObject({ offset: 12 });
    expect(places()[0]).toBe(stoppedIn('c1')[0]);
    expect(listeningState().session?.chapter.id).toBe('c2');
    expect(FakeAudio.instances).toHaveLength(1);
  });

  it('saves the end of a Chapter once when the next one starts by itself', async () => {
    stub();
    await playing();
    act(() => {
      audio().currentTime = 40;
      audio().dispatchEvent(new Event('ended'));
    });
    await waitFor(() => expect(audio().src).toContain('c2-1.m4a'));
    await waitFor(() => expect(audio().paused).toBe(false));
    await act(async () => {});
    expect(stoppedIn('c1')).toHaveLength(1);
    expect(listeningState().session?.chapter.id).toBe('c2');
  });

  it.each([
    ['on the listening page', async () => {}],
    ['on another page', leavePage],
  ])('saves only where the audio is when the next Chapter starts by itself %s', async (_, go) => {
    stub();
    await playing();
    await go();
    act(() => {
      audio().currentTime = 40;
      audio().dispatchEvent(new Event('ended'));
    });
    await waitFor(() => expect(audio().src).toContain('c2-1.m4a'));
    await waitFor(() => expect(stoppedIn('c2').length).toBeGreaterThan(0));
    await act(async () => {});
    expect(stoppedIn('c2')[0].stopped).toMatchObject({ offset: 0 });
    expect(places().filter((p) => p.interaction)).toEqual([]);
  });
});

describe('the place on sign-out', () => {
  const signOutButton = () => screen.getByRole('button', { name: 'Sign out' });

  it('is saved before the sign-out request', async () => {
    stub();
    await playing();
    await userEvent.click(signOutButton());
    await waitFor(() => expect(requests).toContain('logout'));
    expect(requests).toHaveLength(2);
    expect(requests[0]).toMatchObject({ stopped: { chapterId: 'c1', offset: 12 } });
    expect(audio().paused).toBe(true);
  });

  it('does not block signing out when the save fails', async () => {
    let fail = false;
    stub(() => (fail ? new Response('{}', { status: 500 }) : accepted()));
    await playing();
    fail = true;
    await userEvent.click(signOutButton());
    await waitFor(() => expect(requests).toContain('logout'));
  });

  it('waits only so long for a slow save', async () => {
    let slow = false;
    stub(() => (slow ? new Promise<Response>(() => {}) : accepted()));
    await playing();
    slow = true;
    vi.useFakeTimers();
    act(() => signOutButton().click());
    await act(() => vi.advanceTimersByTimeAsync(SIGN_OUT_WAIT_MS - 100));
    expect(requests).not.toContain('logout');
    await act(() => vi.advanceTimersByTimeAsync(200));
    expect(requests).toContain('logout');
  });
});

/** The server's Progress for Book b1, and saves that can be held back. */
function server(initial: { revision: number }) {
  const it = {
    progress: { bookId: 'b1', device: 'phone', updatedAt: '', ...initial } as Record<string, unknown> & { revision: number },
    hold: false,
    release: () => {},
    fetch: undefined as unknown as ReturnType<typeof routeFetch>,
  };
  const answer = (body: Sent & { revision: number }): Response => {
    if (body.revision !== it.progress.revision) return new Response(JSON.stringify({ error: 'x', current: it.progress }), { status: 409 });
    it.progress = { ...it.progress, ...body, revision: body.revision + 1 };
    return new Response(JSON.stringify(it.progress));
  };
  it.fetch = stub(accepted, {
    'GET /api/progress/b1': () => new Response(JSON.stringify(it.progress)),
    'PUT /api/progress/b1': (init?: RequestInit) => {
      const body = JSON.parse(String(init?.body)) as Sent & { revision: number };
      requests.push(body);
      if (!it.hold) return answer(body);
      return new Promise<Response>((resolve) => (it.release = () => resolve(answer(body))));
    },
  });
  return it;
}
const gets = (s: ReturnType<typeof server>) => s.fetch.mock.calls.filter(([u, init]) => u === '/api/progress/b1' && !init?.method).length;
// By the Chapter list, which opens a Chapter as before; the button of a started Book plays from its place.
const firstChapter = () => screen.getByRole('link', { name: /One\s*0:40/ });
const reopen = () => userEvent.click(firstChapter());
const tablet = { device: 'tablet 1', revision: 9, stopped: { chapterId: 'c2', part: 1, offset: 30, sentenceIndex: 1 } };

/** Plays, loses the lead to another device unnoticed, and leaves while the save is held back. */
async function leaveWithSlowSave(onServer: ReturnType<typeof server>) {
  await playing();
  onServer.progress = { ...onServer.progress, ...tablet };
  onServer.hold = true;
  await close();
  await waitFor(() => expect(requests).toHaveLength(1));
  onServer.hold = false;
}

describe('opening a Book again while the save made on leaving is under way', () => {
  it('still asks about another device', async () => {
    const onServer = server({ revision: 0 });
    await leaveWithSlowSave(onServer);
    const before = gets(onServer);
    await reopen();
    await screen.findByText(/First of c1\./);
    await act(async () => {});
    expect(gets(onServer)).toBe(before); // waits for the save
    await act(async () => onServer.release());
    expect((await screen.findByRole('alertdialog')).textContent).toContain('tablet 1');
    expect(onServer.progress).toMatchObject({ revision: 9, stopped: tablet.stopped });
  });

  it('does not take over the other revision when the save is slower than the wait', async () => {
    const onServer = server({ revision: 0 });
    await leaveWithSlowSave(onServer);
    const release = onServer.release;
    const before = gets(onServer);
    vi.useFakeTimers({ shouldAdvanceTime: true });
    await act(async () => firstChapter().click());
    await act(() => vi.advanceTimersByTimeAsync(OPEN_WAIT_MS + 100));
    await waitFor(() => expect(gets(onServer)).toBeGreaterThan(before));
    await act(async () => release());
    await waitFor(() => expect(readPending('b1')).not.toBeNull());
    await act(async () => {});
    expect(readRevision('b1')).toBeLessThan(9);
  });

  it('offers the place where the audio stopped', async () => {
    const onServer = server({ revision: 0 });
    await playing();
    onServer.hold = true;
    await close();
    await waitFor(() => expect(requests).toHaveLength(1));
    onServer.hold = false;
    await reopen();
    await screen.findByText(/First of c1\./);
    await act(async () => onServer.release());
    expect((await screen.findByRole('region', { name: 'Resume' })).textContent).toContain('One, 0:12');
  });
});

describe('going to another Book by its address', () => {
  const other = { ...book, id: 'b2', title: 'Other', chapters: book.chapters };
  const files = Object.fromEntries(
    Object.entries({ ...chapterFiles('c1', 40), ...chapterFiles('c2', 60) }).map(([path, body]) => [path.replace('/b1/', '/b2/'), body])
  );

  it.each(['c1', 'c2'])('moves the session to Chapter %s of that Book', async (cid) => {
    let answer = () => {};
    stub(accepted, { ...files, '/api/library/books/b2': () => new Promise((resolve) => (answer = () => resolve(other))) });
    await playing();
    await act(async () => void navigate(`/books/b2/chapters/${cid}`));
    await act(async () => answer());
    await waitFor(() => expect(audio().src).toContain(`/books/b2/files/audio/${cid}-1.m4a`));
    expect(listeningState().session).toMatchObject({ manifest: { id: 'b2' }, chapter: { id: cid } });
    expect(screen.getByRole('button', { name: 'Play' })).toBeTruthy();
    expect(stoppedIn('c1')).toHaveLength(1);
  });
});

describe('what a new audio position redraws', () => {
  it('leaves the shell alone, and the page too until the Sentence changes', async () => {
    stub();
    await playing();
    await act(async () => {});
    const before = { ...renders };
    act(() => audio().tick(13));
    act(() => audio().tick(14));
    expect(screen.getByText('0:26 left')).toBeTruthy();
    expect(renders).toEqual(before);
    act(() => audio().tick(25));
    expect(renders.reader).toBeGreaterThan(before.reader);
    expect(renders.nav).toBe(before.nav);
  });
});

describe('a save answered after its Chapter is gone', () => {
  it('does not pause the audio that replaced it', async () => {
    let answer: (r: Response) => void = () => {};
    const f = routeFetch({ 'PUT /api/progress/b1': () => new Promise<Response>((resolve) => (answer = resolve)) });
    const chapter = book.chapters[0] as ChapterRef;
    const pause = vi.fn();
    const hook = renderHook(() => useProgress({ manifest: book as PublishedManifest, chapter, sentences: [], time: 5, playing: true, pause }));
    act(() => hook.result.current.leave(5));
    act(() => hook.result.current.leave(5)); // saved already
    await waitFor(() => expect(f.mock.calls.filter(([, init]) => init?.method === 'PUT')).toHaveLength(1));
    hook.unmount();
    await act(async () => answer(new Response(JSON.stringify({ current: { bookId: 'b1', revision: 9, stopped: { chapterId: 'c2' } } }), { status: 409 })));
    expect(pause).not.toHaveBeenCalled();
  });
});

describe('the place while a first start waits for the audio (iOS)', () => {
  it('saves the chosen place, never the start of the Part the element still reports', async () => {
    FakeAudio.ios = true;
    stub();
    app();
    await screen.findByText(/First of c1\./);
    await waitFor(() => expect(audio().src).toContain('c1-1.m4a'));
    await listenFrom(/Second of c1\./);
    await waitFor(() => expect(places().length).toBeGreaterThan(0));
    expect(audio()).toMatchObject({ currentTime: 0, paused: false, muted: true });
    act(() => {
      audio().dispatchEvent(new Event('timeupdate'));
    });
    await userEvent.click(screen.getByRole('button', { name: 'Pause' }));
    await close();
    await act(async () => {});
    for (const sent of places()) {
      for (const place of [sent.stopped, sent.interaction]) {
        if (place) expect(place).toMatchObject({ chapterId: 'c1', offset: 20 });
      }
    }
    expect(places().some((sent) => sent.stopped)).toBe(true);
    expect(audio().muted).toBe(false);
  });
});

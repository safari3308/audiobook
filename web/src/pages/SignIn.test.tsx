import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import App from '../App';
import { fetchInfo, SignInRequired } from '../api/info';
import { ApiError, booksApi } from '../api/books';
import { activateLocale } from '../i18n';
import { rememberFind } from '../lib/chapterSearch';
import { checkSession, session, watchSession } from '../lib/session';
import { useStudioEvents } from '../lib/studioEvents';
import { SessionNotice } from '../components/SessionNotice';
import { SignOutButton } from '../components/SignOutButton';
import { FakeEventSource } from '../test/fakeEventSource';
import { chapterServer, findEditor, place, write } from '../test/editor';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { renderStudio } from '../test/studio';

const required = () => new Response(JSON.stringify({ error: 'sign in required', code: 'signin_required' }), { status: 401 });
const me = { sub: 'u1', role: 'admin' };

beforeEach(() => {
  activateLocale('en');
  rememberFind('b1', { pattern: '', open: false });
  window.history.replaceState(null, '', '/');
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe('a Studio with sign-in, without a session', () => {
  it('asks to sign in', async () => {
    routeFetch({ '/api/info': required });
    renderWithProviders(<App />);
    const link = await screen.findByRole('link', { name: 'Sign in' });
    expect(link.getAttribute('href')).toBe('/auth/login');
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('tells an account that is not an Admin that it has no access', async () => {
    window.history.replaceState(null, '', '/?signin=denied');
    routeFetch({ '/api/info': required });
    renderWithProviders(<App />);
    expect((await screen.findByRole('alert')).textContent).toBe('This account has no access to Studio.');
    expect(screen.getByRole('link', { name: 'Sign in with another account' }).getAttribute('href')).toBe('/auth/login');
  });

  it('takes another 401 for an error', async () => {
    routeFetch({ '/api/info': () => new Response('{}', { status: 401 }) });
    await expect(fetchInfo()).rejects.toThrow('401');
    await expect(fetchInfo()).rejects.not.toBeInstanceOf(SignInRequired);
  });
});

describe('a session that ends', () => {
  it('is noticed from any answer of the API, and so is the return', async () => {
    let signedIn = false;
    routeFetch({
      '/api/studio/books': () => (signedIn ? [] : required()),
      '/api/me': () => (signedIn ? me : required()),
    });
    watchSession();
    watchSession(); // once is enough
    renderWithProviders(<SessionNotice />);
    expect(screen.queryByRole('alert')).toBeNull();
    await act(() => booksApi.list().catch(() => {}));
    const notice = await screen.findByRole('alert');
    const link = within(notice).getByRole('link', { name: 'Sign in again' });
    expect([link.getAttribute('href'), link.getAttribute('target')]).toEqual(['/auth/login', '_blank']);

    await act(() => checkSession()); // still signed out
    expect(screen.getByRole('alert')).toBeTruthy();
    signedIn = true;
    act(() => void window.dispatchEvent(new Event('focus'))); // coming back to the tab asks at once
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
  });

  it('is not read into other answers', async () => {
    routeFetch({
      '/api/studio/books': () => new Response('<html>no</html>', { status: 401 }),
      '/api/studio/books/x': () => new Response('{"error":"no"}', { status: 401 }),
      '/elsewhere': required,
    });
    watchSession();
    await booksApi.list().catch(() => {});
    await booksApi.get('x').catch(() => {});
    await fetch('/elsewhere');
    await new Promise((r) => setTimeout(r, 20));
    expect(session().ended).toBe(false);
  });

  it('keeps the typed text, which is saved after signing in again', async () => {
    const base = '/api/studio/books/b1/chapters/c1';
    const server = chapterServer(base, { id: 'c1', title: 'One', paragraphs: [{ kind: 'text', sentences: [{ id: 'a', text: 'First.' }] }] });
    let signedIn = true;
    const guard = (value: unknown) => (init?: RequestInit) => (signedIn ? (typeof value === 'function' ? (value as (i?: RequestInit) => unknown)(init) : value) : required());
    const routes = {
      '/api/studio/tts?lang=en': { reachable: true, ffmpeg: true, voices: [] },
      '/api/studio/books/b1/narration': { job: null, chapters: [] },
      '/api/studio/books/b1': {
        id: 'b1', title: 'B', author: '', language: 'en', voice: '', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt', hasCover: false,
        chapterCount: 1, createdAt: '', updatedAt: '1', contributors: [], credits: '', undoSplit: false,
        chapters: [{ id: 'c1', title: 'One', excluded: false, paragraphCount: 1, characterCount: 6 }],
      },
      'POST /api/studio/books/b1/scan': { chapters: [], first: { id: '', heading: '' } },
      ...server.routes,
    };
    routeFetch({
      ...Object.fromEntries(Object.entries(routes).map(([k, v]) => [k, guard(v)])),
      '/api/me': () => (signedIn ? me : required()),
    });
    watchSession();
    renderStudio('/books/b1/chapters/c1');
    const editor = await findEditor();

    signedIn = false;
    place(editor, 0);
    write(editor, ' Typed while signed out.');
    await waitFor(() => expect(session().ended).toBe(true), { timeout: 3000 });
    write(editor, ' And more.');
    expect(editor.state.doc.textContent).toContain('And more.');
    expect(server.texts()).toEqual(['First.']);

    signedIn = true;
    await waitFor(() => expect(server.texts()).toEqual(['First. Typed while signed out. And more.']), { timeout: 8000 });
    await waitFor(() => expect(session().ended).toBe(false), { timeout: 4000 });
    // Nothing was sent twice against the same text, so there is no conflict.
    expect(server.calls).toHaveLength(1);
  }, 20_000);
});

describe('several Chapters with unsaved text when the session ends', () => {
  it('are all saved after signing in again, each with its own text', async () => {
    const { openSaver } = await import('../lib/saver');
    const open = (id: string) =>
      openSaver('b2', { id, title: id, excluded: false, headingTitle: false, version: '1', paragraphs: [{ kind: 'text', sentences: [{ id: 'a', text: 'First.' }] }] });
    const servers = ['c1', 'c2', 'c3'].map((id) => chapterServer(`/api/studio/books/b2/chapters/${id}`, { id, title: id, paragraphs: [{ kind: 'text', sentences: [{ id: 'a', text: 'First.' }] }] }));
    let signedIn = false;
    const routes = Object.assign({}, ...servers.map((s) => s.routes)) as Record<string, unknown>;
    routeFetch({
      ...Object.fromEntries(
        Object.entries(routes).map(([k, v]) => [k, (init?: RequestInit) => (signedIn ? (typeof v === 'function' ? (v as (i?: RequestInit) => unknown)(init) : v) : required())])
      ),
      '/api/me': () => (signedIn ? me : required()),
    });
    watchSession();
    const savers = ['c1', 'c2', 'c3'].map(open);
    savers.forEach((s, i) => s.edit({ ...s.draft, title: `Typed ${i}` }));
    await waitFor(() => expect(session().ended).toBe(true), { timeout: 4000 });
    expect(savers.every((s) => s.dirty())).toBe(true);
    signedIn = true;
    await waitFor(() => expect(savers.some((s) => s.dirty())).toBe(false), { timeout: 10_000 });
    expect(servers.map((s) => s.calls.length)).toEqual([1, 1, 1]);
  }, 20_000);
});

function Stream() {
  return <p>{useStudioEvents().events.length}</p>;
}

describe('the event stream', () => {
  beforeEach(() => {
    FakeEventSource.instances = [];
    vi.stubGlobal('EventSource', FakeEventSource);
  });

  it('waits for the sign-in when the session ended, and asks nothing on its own behalf', async () => {
    let signedIn = false;
    const f = routeFetch({ '/api/me': () => (signedIn ? me : required()) });
    watchSession();
    vi.useFakeTimers();
    const view = renderWithProviders(<Stream />);
    const first = FakeEventSource.last;
    first.readyState = 2;
    act(() => first.fail());
    act(() => first.fail());
    await act(() => vi.advanceTimersByTimeAsync(9000));
    expect(session().ended).toBe(true);
    expect(FakeEventSource.instances).toHaveLength(1);
    // Only the session's own question, every two seconds.
    expect(f.mock.calls.length).toBeLessThanOrEqual(5);
    signedIn = true;
    await act(() => vi.advanceTimersByTimeAsync(2500));
    expect(FakeEventSource.instances).toHaveLength(2);
    expect(first.closed).toBe(true);

    // Leaving while it waits opens nothing more.
    signedIn = false;
    FakeEventSource.last.readyState = 2;
    act(() => FakeEventSource.last.fail());
    await act(() => vi.advanceTimersByTimeAsync(100));
    view.unmount();
    signedIn = true;
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(FakeEventSource.instances).toHaveLength(2);
  });

  it('is opened again shortly when a proxy ended it for good', async () => {
    routeFetch({ '/api/me': me });
    watchSession();
    vi.useFakeTimers();
    const view = renderWithProviders(<Stream />);
    const first = FakeEventSource.last;
    act(() => first.fail()); // a lost connection: the browser tries again itself
    await act(() => vi.advanceTimersByTimeAsync(2500));
    expect(FakeEventSource.instances).toHaveLength(1);

    first.readyState = 2;
    act(() => first.fail());
    act(() => first.fail());
    await act(() => vi.advanceTimersByTimeAsync(2500));
    expect(session().ended).toBe(false);
    expect(FakeEventSource.instances).toHaveLength(2);
    expect(first.closed).toBe(true);

    // Leaving while it waits opens nothing more.
    FakeEventSource.last.readyState = 2;
    act(() => FakeEventSource.last.fail());
    view.unmount();
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(FakeEventSource.instances).toHaveLength(2);
  });

  it('is left to the browser without sign-in', async () => {
    vi.useFakeTimers();
    const view = renderWithProviders(<Stream />);
    FakeEventSource.last.readyState = 2;
    act(() => FakeEventSource.last.fail());
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(FakeEventSource.instances).toHaveLength(1);
    view.unmount();
  });
});

describe('Sign out', () => {
  const assign = vi.fn();
  beforeEach(() => {
    assign.mockReset();
    vi.stubGlobal('location', { ...window.location, href: 'http://localhost/', assign });
  });

  it('is not there without sign-in', () => {
    renderWithProviders(<SignOutButton />);
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('signs out and starts over', async () => {
    const f = routeFetch({ 'POST /auth/logout': 204 });
    watchSession();
    renderWithProviders(<SignOutButton />);
    await userEvent.click(screen.getByRole('button', { name: 'Sign out' }));
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/'));
    expect(f).toHaveBeenCalledTimes(1);
  });

  it('says when the server could not be told', async () => {
    routeFetch({
      'POST /auth/logout': () => {
        throw new TypeError('Failed to fetch');
      },
    });
    watchSession();
    renderWithProviders(<SignOutButton />);
    await userEvent.click(screen.getByRole('button', { name: 'Sign out' }));
    expect((await screen.findByRole('alert')).textContent).toBe('Could not sign out. Try again.');
    expect(assign).not.toHaveBeenCalled();
  });

  it('asks before text that cannot be saved is lost', async () => {
    const { openSaver } = await import('../lib/saver');
    const f = routeFetch({ 'PUT /api/studio/books/b1/chapters/c1/text': required, 'POST /auth/logout': 204, '/api/me': required });
    watchSession();
    const saver = openSaver('b1', { id: 'c1', title: 'One', excluded: false, headingTitle: false, version: '1', paragraphs: [{ kind: 'text', sentences: [{ id: 'a', text: 'First.' }] }] });
    saver.edit({ ...saver.draft, title: 'Changed' });
    renderWithProviders(<SignOutButton />);
    await userEvent.click(screen.getByRole('button', { name: 'Sign out' }));
    const dialog = await screen.findByRole('alertdialog');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    expect(saver.dirty()).toBe(true);
    expect(f.mock.calls.some(([u]) => u === '/auth/logout')).toBe(false);

    await userEvent.click(screen.getByRole('button', { name: 'Sign out' }));
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Sign out' }));
    await waitFor(() => expect(assign).toHaveBeenCalled());
  });
});

describe('an import that the proxy refuses', () => {
  const upload = async (answer: () => Response) => {
    routeFetch({ '/api/studio/books': [], 'POST /api/studio/books': answer });
    renderStudio('/');
    await screen.findByText('No books yet');
    await userEvent.upload(screen.getByTestId('import-input'), new File(['x'], 'a.txt'));
    return (await screen.findByRole('alert')).textContent;
  };

  it('says that the file is too large for this address', async () => {
    expect(await upload(() => new Response('<html>413 Payload Too Large</html>', { status: 413 }))).toBe('This file is too large to send through this address');
  });

  it("keeps Studio's own words for its own limit", async () => {
    expect(await upload(() => new Response(JSON.stringify({ error: 'the file is too large' }), { status: 413 }))).toBe('the file is too large');
  });

  it('is told apart on the error', async () => {
    routeFetch({ '/api/studio/books': () => new Response('', { status: 413 }) });
    await expect(booksApi.list()).rejects.toSatisfy((e) => e instanceof ApiError && e.blockedByProxy);
  });
});

describe('after signing in again', () => {
  it('loads what failed meanwhile', async () => {
    let signedIn = false;
    routeFetch({
      '/api/studio/books': () => (signedIn ? [] : required()),
      '/api/studio/tts?lang=en': { reachable: false, voices: [] },
      '/api/studio/books/b1/chapters/c1': () => (signedIn ? { id: 'c1', title: 'Back', excluded: false, headingTitle: false, version: '1', paragraphs: [] } : required()),
      '/api/me': () => (signedIn ? me : required()),
    });
    watchSession();
    const { renderHook } = await import('@testing-library/react');
    const { useBooks } = await import('../hooks/useBooks');
    const { useChapterDraft } = await import('../hooks/useChapterDraft');
    const books = renderHook(() => useBooks());
    const draft = renderHook(() => useChapterDraft('b1', 'c1'));
    await waitFor(() => expect(books.result.current.status).toBe('error'));
    await waitFor(() => expect(draft.result.current.error).not.toBe(''));
    signedIn = true;
    await act(() => checkSession());
    await waitFor(() => expect(books.result.current.status).toBe('ready'));
    await waitFor(() => expect(draft.result.current.saver?.chapter.title).toBe('Back'));
  });
});

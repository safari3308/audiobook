import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { signOut } from '../api/auth';
import { booksApi, type OpenChapter } from '../api/books';
import type { ConnectionState } from '../api/pairing';
import { ConnectForm } from '../components/ConnectForm';
import { SignOutButton } from '../components/SignOutButton';
import { activateLocale } from '../i18n';
import { rememberFind } from '../lib/chapterSearch';
import { openSaver } from '../lib/saver';
import { session, watchSession } from '../lib/session';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { choose, renderStudio } from '../test/studio';

const required = () => new Response(JSON.stringify({ error: 'sign in required', code: 'signin_required' }), { status: 401 });
const me = { sub: 'u1', role: 'admin' };
const textURL = 'PUT /api/studio/books/b1/chapters/c1/text';
const chapter: OpenChapter = {
  id: 'c1', title: 'One', excluded: false, headingTitle: false, version: '1',
  paragraphs: [{ kind: 'text', sentences: [{ id: 'a', text: 'First.' }] }],
};
const assign = vi.fn();
const reload = vi.fn();

beforeEach(() => {
  activateLocale('en');
  rememberFind('b1', { pattern: '', open: false });
  assign.mockReset();
  reload.mockReset();
  vi.stubGlobal('location', { ...window.location, href: 'http://localhost/', assign, reload });
});
afterEach(() => vi.unstubAllGlobals());

/** A server whose answer to sign-out waits for `answer`; saving works while `saving` says so. */
function server(saving: () => boolean = () => true) {
  let answer: (res: Response) => void = () => {};
  const saved: string[] = [];
  const f = routeFetch({
    [textURL]: (init?: RequestInit) => {
      if (!saving()) return required();
      saved.push(String(init?.body));
      return { ...chapter, version: String(saved.length + 1) };
    },
    'POST /auth/logout': () => new Promise<Response>((resolve) => (answer = resolve)),
    '/api/me': () => (saving() ? me : required()),
  });
  watchSession();
  const answered = (status = 204) => act(async () => answer(new Response(null, { status })));
  const logouts = () => f.mock.calls.filter(([u]) => u === '/auth/logout').length;
  return { saved, answered, logouts };
}

const button = () => screen.getByRole('button', { name: 'Sign out' });

describe('text typed while Sign out is on its way', () => {
  it('cannot be typed: the page takes no input until it leaves', async () => {
    const s = server();
    renderWithProviders(<SignOutButton />);
    const keys = vi.fn();
    window.addEventListener('keydown', keys);
    await userEvent.click(button());
    await waitFor(() => expect(s.logouts()).toBe(1));
    const overlay = screen.getByRole('status');
    expect(overlay.textContent).toBe('Signing out…');
    expect(document.activeElement).toBe(overlay);
    // The rest of the page is inert, and the selection is no longer where text could be written.
    const rest = [...document.body.children].filter((e) => e !== overlay);
    expect(rest.length).toBeGreaterThan(0);
    expect(rest.every((e) => e.hasAttribute('inert'))).toBe(true);
    expect(rest.some((e) => e.contains(window.getSelection()?.anchorNode ?? null))).toBe(false);
    await userEvent.keyboard('a{Tab}{Enter}');
    expect(keys).not.toHaveBeenCalled();
    expect(document.activeElement).toBe(overlay);
    window.removeEventListener('keydown', keys);
    await s.answered();
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/'));
  });

  it('stays on the page and is saved later, should it get in all the same', async () => {
    let signedIn = true;
    const s = server(() => signedIn);
    const saver = openSaver('b1', chapter);
    renderWithProviders(<SignOutButton />);
    await userEvent.click(button());
    await waitFor(() => expect(s.logouts()).toBe(1));
    saver.edit({ ...saver.draft, title: 'Late' });
    signedIn = false;
    await s.answered();
    await waitFor(() => expect(screen.queryByRole('status')).toBeNull());
    expect(assign).not.toHaveBeenCalled();
    expect(saver.dirty()).toBe(true);
    await waitFor(() => expect(session().ended).toBe(true));
    expect(window.dispatchEvent(new Event('beforeunload', { cancelable: true }))).toBe(false);

    // Trying again asks first, because this text cannot be saved now; staying keeps it.
    await userEvent.click(button());
    const dialog = await screen.findByRole('alertdialog');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    expect(document.activeElement).toBe(button());
    expect(s.logouts()).toBe(1);

    signedIn = true;
    await waitFor(() => expect(saver.dirty()).toBe(false), { timeout: 8000 });
    await userEvent.click(button());
    await waitFor(() => expect(s.logouts()).toBe(2));
    await s.answered();
    await waitFor(() => expect(assign).toHaveBeenCalled());
  }, 15_000);
});

describe('a sign-out the server did not take', () => {
  it.each([200, 403, 502])('is shown as failed for a %i, keeps the text and can be tried again', async (status) => {
    const s = server();
    const saver = openSaver('b1', chapter);
    renderWithProviders(<SignOutButton />);
    await userEvent.click(button());
    await waitFor(() => expect(s.logouts()).toBe(1));
    await s.answered(status);
    expect((await screen.findByRole('alert')).textContent).toBe('Could not sign out. Try again.');
    expect(assign).not.toHaveBeenCalled();
    expect(screen.queryByRole('status')).toBeNull();
    expect(document.querySelector('[inert]')).toBeNull();
    expect(document.activeElement).toBe(button());
    saver.edit({ ...saver.draft, title: 'After' });
    await waitFor(() => expect(s.saved).toHaveLength(1), { timeout: 4000 });
    await userEvent.click(button());
    await waitFor(() => expect(s.logouts()).toBe(2));
    expect(screen.queryByRole('alert')).toBeNull();
    await s.answered();
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/'));
  });

  it('is an error for every caller', async () => {
    routeFetch({ 'POST /auth/logout': 502 });
    await expect(signOut()).rejects.toThrow('502');
  });
});

describe('a page the Back button brings back', () => {
  it('is loaded again', () => {
    renderWithProviders(<SignOutButton />);
    window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: false }));
    expect(reload).not.toHaveBeenCalled();
    window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true }));
    expect(reload).toHaveBeenCalledOnce();
  });
});

describe('Sign out with unsaved Book details', () => {
  it('asks first; staying keeps them, and giving them up signs out', async () => {
    const book = {
      id: 'b1', title: 'B', author: '', language: 'en', voice: '', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
      hasCover: false, chapterCount: 0, createdAt: '', updatedAt: '1', contributors: [], credits: '', chapters: [],
    };
    const f = routeFetch({
      '/api/studio/tts?lang=en': { reachable: false, voices: [] },
      '/api/studio/books/b1/narration': { job: null, chapters: [] },
      '/api/studio/books/b1': book,
      'POST /auth/logout': 204,
    });
    watchSession();
    renderStudio('/books/b1');
    await choose('Book actions', 'Book details');
    await userEvent.type(screen.getByRole('textbox', { name: 'Title' }), ' II');

    await userEvent.click(button());
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Cancel' }));
    expect(f.mock.calls.some(([u]) => u === '/auth/logout')).toBe(false);
    expect((screen.getByRole('textbox', { name: 'Title' }) as HTMLInputElement).value).toBe('B II');

    await userEvent.click(button());
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Discard' }));
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/'));
    expect(window.dispatchEvent(new Event('beforeunload', { cancelable: true }))).toBe(true);
  });
});

describe('a 404 that is not from Studio', () => {
  it.each([
    ['a proxy page', () => new Response('<html>404</html>', { status: 404 }), 'retrying'],
    ['an empty answer', () => new Response(null, { status: 404 }), 'retrying'],
    ['Studio itself', () => new Response(JSON.stringify({ error: 'not found' }), { status: 404 }), 'gone'],
  ])('from %s', async (_, answer, state) => {
    let broken = true;
    const saved: unknown[] = [];
    routeFetch({
      [textURL]: (init?: RequestInit) => {
        if (broken) return answer();
        saved.push(init?.body);
        return { ...chapter, version: '2' };
      },
    });
    const saver = openSaver('b1', chapter);
    saver.edit({ ...saver.draft, title: 'Typed' });
    await act(() => saver.flush());
    expect(saver.snapshot().state).toBe(state);
    if (state === 'gone') return;
    broken = false;
    await waitFor(() => expect(saved).toHaveLength(1), { timeout: 8000 });
    expect(saver.dirty()).toBe(false);
  }, 12_000);

  it('is marked on the error', async () => {
    routeFetch({ '/api/studio/books': 404 });
    await expect(booksApi.list()).rejects.toMatchObject({ foreign: true, blockedByProxy: false });
  });
});

describe('connecting to Hosting after the session ended', () => {
  it('still says that it did not work', async () => {
    routeFetch({ 'POST /api/studio/pairing': required });
    renderWithProviders(<ConnectForm connection={{ connected: false, address: 'https://books.example.com', name: 'mac', fixedAddress: false } as unknown as ConnectionState} onConnected={() => {}} />);
    await userEvent.type(screen.getByLabelText('Code'), 'ABCD-EFGH');
    await userEvent.click(screen.getByRole('button', { name: 'Connect' }));
    expect((await screen.findByRole('alert')).textContent).toBe('Could not connect. Try again.');
  });
});

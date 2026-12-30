import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Navigate, Route, Routes } from 'react-router-dom';
import type { AdminBook, AdminStorage, AudioMove } from '../api/admin';
import { activateLocale } from '../i18n';
import { AdminBooksPage } from '../pages/AdminBooksPage';
import { AdminMovesPage } from '../pages/AdminMovesPage';
import { AdminStoragesPage } from '../pages/AdminStoragesPage';
import { AdminStudiosPage } from '../pages/AdminStudiosPage';
import { ReaderSettingsPage } from '../pages/ReaderSettingsPage';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { AdminIndexRedirect, AdminShell } from './AdminShell';
import { BottomNav } from './BottomNav';
import { HostingRoot } from './HostingRoot';
import { HostingShell } from './HostingShell';

beforeEach(() => {
  localStorage.clear();
  activateLocale('en');
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const adminMe = { sub: 'u1', name: 'Admin User', email: 'admin@example.com', role: 'admin' };
const storage = (over: Partial<AdminStorage> = {}): AdminStorage => ({
  name: 'main',
  label: 'Cloud',
  kind: 's3',
  main: true,
  state: 'ready',
  reachable: true,
  configured: true,
  counted: true,
  usedBytes: 1_000_000,
  limitBytes: 10_000_000,
  freeingBytes: 0,
  retiringBytes: 0,
  ...over,
});
const book: AdminBook = {
  id: 'b1',
  title: 'Dune',
  publishedAt: '2026-12-01T10:00:00Z',
  audioBytes: 2_000_000,
  audioStorage: 'Cloud',
  configured: true,
  frees: [],
};
const activeMove: AudioMove = {
  id: 1,
  book: 'b1',
  title: 'Dune',
  from: 'main',
  to: 'nas',
  state: 'copying',
  filesDone: 1,
  filesTotal: 4,
  bytesDone: 500_000,
  bytesTotal: 2_000_000,
};

function renderAdmin(route = '/admin') {
  return renderWithProviders(
    <Routes>
      <Route element={<HostingRoot />}>
        <Route path="/" element={<p>Library home</p>} />
        <Route path="/settings" element={<p>Settings home</p>} />
        <Route path="/admin" element={<AdminShell />}>
          <Route index element={<AdminIndexRedirect />} />
          <Route path="books" element={<AdminBooksPage />} />
          <Route path="storages" element={<AdminStoragesPage />} />
          <Route path="moves" element={<AdminMovesPage />} />
          <Route path="studios" element={<AdminStudiosPage />} />
          <Route path="*" element={<Navigate to="/admin" replace />} />
        </Route>
      </Route>
    </Routes>,
    route,
  );
}

describe('AdminShell and nested routes', () => {
  it('shows auth gate when signed out and forbidden notice for basic users without calling admin APIs', async () => {
    routeFetch({ '/api/me': () => new Response(JSON.stringify({ code: 'signin_required' }), { status: 401 }) });
    const first = renderAdmin();
    expect((await screen.findByRole('link', { name: 'Sign in' })).getAttribute('href')).toBe('/auth/login');
    first.unmount();

    const fetchMock = routeFetch({ '/api/me': { sub: 'u2', email: 'fan@example.com', role: 'basic' } });
    renderAdmin();
    expect((await screen.findByRole('alert')).textContent).toContain('Only an Admin can open this page.');
    expect(fetchMock.mock.calls.some(([url]) => String(url).startsWith('/api/admin/'))).toBe(false);
  });

  it('shows forbidden notice when server rejects offline/legacy user with 403', async () => {
    routeFetch({
      '/api/me': 404,
      '/api/admin/studios': 403,
      '/api/admin/storages': 403,
      '/api/admin/books': 403,
      '/api/admin/storage-kinds': 403,
    });
    renderAdmin('/admin/books');
    expect((await screen.findByRole('alert')).textContent).toContain('Only an Admin can open this page.');
    expect(screen.queryByRole('navigation', { name: 'Admin sections' })).toBeNull();
  });

  it('redirects /admin to /admin/storages when status.state is not ready', async () => {
    routeFetch({
      '/api/me': adminMe,
      '/api/admin/studios': { studios: [], code: { id: '', state: 'none', secondsLeft: 0 }, sharedToken: false },
      '/api/admin/storage-kinds': { kinds: [] },
      '/api/admin/storages': { storages: [], status: { state: 'none', readOnly: false, hasMasterKey: true } },
      '/api/admin/books': () => new Response(JSON.stringify({ code: 'library_none' }), { status: 503 }),
    });
    renderAdmin('/admin');
    expect(await screen.findByText('No Storage is set up yet.')).toBeTruthy();
  });

  it('redirects /admin to /admin/books when ready, shows live Moves badge, and preserves Pairing Code across tabs', async () => {
    let activeCode = { id: '', state: 'none', secondsLeft: 0 };
    const fetchMock = routeFetch({
      '/api/me': adminMe,
      '/api/admin/studios': () => ({ studios: [], code: activeCode, sharedToken: false }),
      'POST /api/admin/pairing-code': () => {
        activeCode = { id: 'p1', state: 'active', secondsLeft: 300 };
        return { code: 'ABCD-EFGH', id: 'p1', secondsLeft: 300 };
      },
      '/api/admin/storage-kinds': { kinds: [] },
      '/api/admin/storages': {
        storages: [storage(), storage({ name: 'nas', label: 'NAS', main: false })],
        status: { state: 'ready', readOnly: false, hasMasterKey: true },
      },
      '/api/admin/books': { books: [book] },
      '/api/admin/audio-moves': { moves: [activeMove] },
    });

    renderAdmin('/admin');
    expect(await screen.findByText('Dune')).toBeTruthy();

    // Live active-move badge shows "1 active" in nav (desktop sidebar + mobile tabs).
    await waitFor(() => expect(screen.getAllByText('1 active').length).toBeGreaterThan(0));

    // Switch to Studios, create a pairing code, switch away, and return — code persists!
    const nav = within(screen.getAllByRole('navigation', { name: 'Admin sections' })[0]);
    await userEvent.click(nav.getByRole('link', { name: 'Studios' }));
    await userEvent.click(await screen.findByRole('button', { name: 'Connect a Studio' }));
    expect(await screen.findByText('ABCD-EFGH')).toBeTruthy();

    await userEvent.click(nav.getByRole('link', { name: 'Storages' }));
    expect(await screen.findByText('NAS')).toBeTruthy();

    await userEvent.click(nav.getByRole('link', { name: 'Studios' }));
    expect(await screen.findByText('ABCD-EFGH')).toBeTruthy();

    // Check Back to Library and Profile chip (visible name + Settings cue, no masking aria-label).
    expect(screen.getByRole('link', { name: 'Back to Library' }).getAttribute('href')).toBe('/');
    const profileChip = screen.getByRole('link', { name: /Admin User.*Settings/ });
    expect(profileChip.getAttribute('href')).toBe('/settings');
    expect(profileChip.getAttribute('aria-label')).toBeNull();

    // No duplicate heading on /admin/storages.
    await userEvent.click(nav.getByRole('link', { name: 'Storages' }));
    expect(screen.getAllByRole('heading', { name: 'Storages' })).toHaveLength(1);
    expect(screen.getByRole('heading', { name: 'Storages', level: 2 }).className).not.toContain('hidden');

    // Moves tab shows active move; /api/admin/studios was only fetched during mount & pairing action, not on tab switches.
    await userEvent.click(nav.getByRole('link', { name: /Moves/ }));
    expect(await screen.findByText('From Cloud to NAS')).toBeTruthy();

    const bookFetches = fetchMock.mock.calls.filter(([url]) => url === '/api/admin/books').length;
    expect(bookFetches).toBe(1);
  });

  it('shows empty state on /admin/moves when <= 1 configured Storage exists', async () => {
    routeFetch({
      '/api/me': adminMe,
      '/api/admin/studios': { studios: [], code: { id: '', state: 'none', secondsLeft: 0 }, sharedToken: false },
      '/api/admin/storage-kinds': { kinds: [] },
      '/api/admin/storages': { storages: [storage()], status: { state: 'ready', readOnly: false, hasMasterKey: true } },
      '/api/admin/books': { books: [book] },
    });
    renderAdmin('/admin/moves');
    expect(await screen.findByText('Audio Moves need at least two configured Storages.')).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Go to Storages' }).getAttribute('href')).toBe('/admin/storages');
  });

  it('does not show <= 1 Storage empty state on /admin/moves when /api/admin/storages fails or is loading', async () => {
    routeFetch({
      '/api/me': adminMe,
      '/api/admin/studios': { studios: [], code: { id: '', state: 'none', secondsLeft: 0 }, sharedToken: false },
      '/api/admin/storage-kinds': { kinds: [] },
      '/api/admin/storages': 500,
      '/api/admin/books': { books: [book] },
    });
    renderAdmin('/admin/moves');
    expect((await screen.findByRole('alert')).textContent).toContain('Could not reach the server.');
    expect(screen.queryByText('Audio Moves need at least two configured Storages.')).toBeNull();
  });

  it('stays on /admin/books when a move request is refused or fails', async () => {
    routeFetch({
      '/api/me': adminMe,
      '/api/admin/studios': { studios: [], code: { id: '', state: 'none', secondsLeft: 0 }, sharedToken: false },
      '/api/admin/storage-kinds': { kinds: [] },
      '/api/admin/storages': {
        storages: [storage(), storage({ name: 'nas', label: 'NAS', main: false })],
        status: { state: 'ready', readOnly: false, hasMasterKey: true },
      },
      '/api/admin/books': { books: [book] },
      '/api/admin/audio-moves': { moves: [] },
      'POST /api/admin/audio-moves': {
        refused: [{ book: 'b1', error: 'already in target', code: 'already_there' }],
      },
    });
    renderAdmin('/admin/books');
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Dune' }));
    await userEvent.click(screen.getByRole('button', { name: 'Move audio' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Move' }));
    expect(await screen.findByText(/The audio is in that storage already\./)).toBeTruthy();
    expect(screen.getByRole('heading', { name: 'Books', level: 2 })).toBeTruthy();
  });

  it('keeps /api/me mounted across Hosting <-> Admin navigation without refetching', async () => {
    const fetchMock = routeFetch({
      '/api/me': adminMe,
      '/api/admin/studios': { studios: [], code: { id: '', state: 'none', secondsLeft: 0 }, sharedToken: false },
      '/api/admin/storage-kinds': { kinds: [] },
      '/api/admin/storages': { storages: [storage()], status: { state: 'ready', readOnly: false, hasMasterKey: true } },
      '/api/admin/books': { books: [book] },
    });
    renderWithProviders(
      <Routes>
        <Route element={<HostingRoot />}>
          <Route element={<HostingShell />}>
            <Route index element={<p>library view</p>} />
          </Route>
          <Route path="admin" element={<AdminShell />}>
            <Route index element={<AdminIndexRedirect />} />
            <Route path="books" element={<AdminBooksPage />} />
          </Route>
        </Route>
      </Routes>,
      '/',
    );
    await screen.findByText('library view');
    await userEvent.click(screen.getByRole('button', { name: 'Account menu' }));
    await userEvent.click(screen.getByRole('link', { name: 'Admin' }));
    expect(await screen.findByText('Dune')).toBeTruthy();
    await userEvent.click(screen.getByRole('link', { name: 'Back to Library' }));
    expect(await screen.findByText('library view')).toBeTruthy();
    expect(fetchMock.mock.calls.filter(([url]) => url === '/api/me')).toHaveLength(1);
  });

  it('navigates from /admin/books to /admin/moves after starting an Audio Move', async () => {
    let moved = false;
    routeFetch({
      '/api/me': adminMe,
      '/api/admin/studios': { studios: [], code: { id: '', state: 'none', secondsLeft: 0 }, sharedToken: false },
      '/api/admin/storage-kinds': { kinds: [] },
      '/api/admin/storages': {
        storages: [storage(), storage({ name: 'nas', label: 'NAS', main: false })],
        status: { state: 'ready', readOnly: false, hasMasterKey: true },
      },
      '/api/admin/books': { books: [book] },
      '/api/admin/audio-moves': () => ({ moves: moved ? [activeMove] : [] }),
      'POST /api/admin/audio-moves': () => {
        moved = true;
        return { refused: [] };
      },
    });
    renderAdmin('/admin/books');
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Dune' }));
    await userEvent.click(screen.getByRole('button', { name: 'Move audio' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Move' }));
    expect(await screen.findByText('From Cloud to NAS')).toBeTruthy();
  });
});

describe('Hosting navigation updates', () => {
  it('trims BottomNav to 3 items without Settings', () => {
    renderWithProviders(<BottomNav />);
    const links = screen.getAllByRole('link').map((el) => el.textContent);
    expect(links).toEqual(['Library', 'Reading', 'Downloads']);
  });

  it('replaces header LanguageSwitch with ProfileMenu in HostingShell and moves Language into ReaderSettingsPage', async () => {
    const onLocaleChange = vi.fn();
    routeFetch({ '/api/me': adminMe });
    renderWithProviders(
      <Routes>
        <Route element={<HostingRoot />}>
          <Route element={<HostingShell />}>
            <Route index element={<p>library view</p>} />
            <Route path="settings" element={<ReaderSettingsPage locale="en" onLocaleChange={onLocaleChange} />} />
          </Route>
        </Route>
      </Routes>,
      '/settings',
    );
    expect(await screen.findByRole('button', { name: 'Account menu' })).toBeTruthy();
    const header = screen.getByRole('banner');
    expect(within(header).queryByRole('group', { name: 'Language' })).toBeNull();
    const main = screen.getByRole('main');
    const langGroup = within(main).getByRole('group', { name: 'Language' });
    await userEvent.click(within(langGroup).getByRole('button', { name: 'Tiếng Việt' }));
    expect(onLocaleChange).toHaveBeenCalledWith('vi');
  });
});

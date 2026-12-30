import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Route, Routes } from 'react-router-dom';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { fetchMe } from '../api/auth';
import { activateLocale } from '../i18n';
import { ReaderSettingsPage } from '../pages/ReaderSettingsPage';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { HostingRoot } from './HostingRoot';
import { HostingShell } from './HostingShell';

beforeEach(() => {
  localStorage.clear();
  activateLocale('en');
});
afterEach(() => vi.unstubAllGlobals());

function shell(route = '/') {
  return renderWithProviders(
    <Routes>
      <Route element={<HostingRoot />}>
        <Route element={<HostingShell />}>
          <Route index element={<p>library page</p>} />
          <Route path="settings" element={<ReaderSettingsPage locale="en" onLocaleChange={() => {}} />} />
        </Route>
      </Route>
    </Routes>,
    route
  );
}

const json = (body: unknown, status = 200) => () => new Response(JSON.stringify(body), { status });

describe('sign-in gate', () => {
  it('shows a sign-in button when signed out', async () => {
    routeFetch({ '/api/me': json({ error: 'x', code: 'signin_required' }, 401) });
    shell();
    const link = await screen.findByRole('link', { name: 'Sign in' });
    expect(link.getAttribute('href')).toBe('/auth/login');
    expect(screen.queryByText('library page')).toBeNull();
  });

  it('breaks long titles and names instead of widening the page', async () => {
    routeFetch({ '/api/me': json({ sub: 'u1', role: 'basic' }) });
    shell();
    await screen.findByText('library page');
    expect(screen.getByRole('main').classList).toContain('wrap-anywhere');
  });

  it('explains when sign-in is not set up', async () => {
    routeFetch({ '/api/me': json({ error: 'x', code: 'signin_unavailable' }, 401) });
    shell();
    expect((await screen.findByRole('alert')).textContent).toContain('Sign-in is not set up yet');
  });

  it('lets a signed-in Listener through and signs out', async () => {
    const assign = vi.fn();
    vi.stubGlobal('location', { ...window.location, assign });
    const calls: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? 'GET'} ${url}`);
      if (url === '/api/me') return new Response(JSON.stringify({ sub: 'u1', email: 'fan@x.com', name: 'Fan', role: 'basic' }));
      return new Response(null, { status: 204 });
    }));
    shell('/settings');
    expect(await screen.findByText('fan@x.com')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Sign out' }));
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/'));
    expect(calls).toContain('POST /auth/logout');
  });

  it('opens the reader when the server cannot be asked or has no sign-in route', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('offline'); }));
    shell();
    expect(await screen.findByText('library page')).toBeTruthy();
    vi.stubGlobal('fetch', vi.fn(async () => new Response('', { status: 404 })));
    shell();
    expect((await screen.findAllByText('library page')).length).toBeGreaterThan(0);
  });

  it('says so when sign out fails', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url === '/api/me') return new Response(JSON.stringify({ sub: 'u1', email: 'fan@x.com', role: 'basic' }));
      throw new TypeError('offline');
    }));
    shell('/settings');
    await userEvent.click(await screen.findByRole('button', { name: 'Sign out' }));
    expect((await screen.findByRole('alert')).textContent).toContain('Could not sign out');
  });

  it('hides the account box in dev mode', async () => {
    routeFetch({ '/api/me': json({ sub: 'dev', name: 'Developer', role: 'admin' }) });
    shell('/settings');
    expect(await screen.findByRole('combobox', { name: 'Text size' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Sign out' })).toBeNull();
  });
});

describe('fetchMe', () => {
  it('does not trust a 200 that is not JSON', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('<html>proxy login</html>')));
    expect(await fetchMe()).toEqual({ status: 'offline' });
  });

  it('treats an unreadable 401 as signed out', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('nope', { status: 401 })));
    expect(await fetchMe()).toEqual({ status: 'signed-out' });
  });
});

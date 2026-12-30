import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Link, Route, Routes, useNavigate } from 'react-router-dom';
import { activateLocale } from '../i18n';
import { getProfileSummary } from '../lib/profile';
import { renderWithProviders } from '../test/helpers';
import { ProfileMenu } from './ProfileMenu';

beforeEach(() => {
  localStorage.clear();
  activateLocale('en');
});
afterEach(() => vi.unstubAllGlobals());

describe('getProfileSummary', () => {
  it('uses name initial and keeps distinct email', () => {
    expect(getProfileSummary({ sub: 'u1', name: 'alice', email: 'alice@example.com', role: 'admin' })).toEqual({
      initial: 'A',
      displayName: 'alice',
      email: 'alice@example.com',
      isAdmin: true,
      canSignOut: true,
    });
  });

  it('falls back to email when name is absent and hides duplicate email', () => {
    expect(getProfileSummary({ sub: 'u1', name: '   ', email: 'reader@example.com', role: 'basic' })).toEqual({
      initial: 'R',
      displayName: 'reader@example.com',
      email: null,
      isAdmin: false,
      canSignOut: true,
    });
  });

  it('handles dev mode and missing identity safely', () => {
    expect(getProfileSummary({ sub: 'dev', name: 'Developer', role: 'admin' })).toEqual({
      initial: 'D',
      displayName: 'Developer',
      email: null,
      isAdmin: true,
      canSignOut: false,
    });
    expect(getProfileSummary(null)).toEqual({
      initial: '?',
      displayName: null,
      email: null,
      isAdmin: false,
      canSignOut: false,
    });
  });
});

describe('ProfileMenu', () => {
  const show = (me: Parameters<typeof ProfileMenu>[0]['me'], route = '/') =>
    renderWithProviders(
      <>
        <ProfileMenu me={me} />
        <button type="button">Outside</button>
        <Routes>
          <Route path="/" element={<Link to="/reading">Go reading</Link>} />
          <Route path="/reading" element={<p>Reading route</p>} />
          <Route path="/settings" element={<p>Settings route</p>} />
          <Route path="/admin" element={<p>Admin route</p>} />
        </Routes>
      </>,
      route,
    );

  it('shows Admin and Sign out for OIDC admin and closes on Escape, outside click, and route change', async () => {
    const assign = vi.fn();
    vi.stubGlobal('location', { ...window.location, assign });
    const fetchMock = vi.fn(async () => new Response(null, { status: 204 }));
    vi.stubGlobal('fetch', fetchMock);

    show({ sub: 'u1', name: 'Minh', email: 'minh@example.com', role: 'admin' });
    const button = screen.getByRole('button', { name: 'Account menu' });
    expect(button.textContent).toBe('M');

    await userEvent.click(button);
    const menu = within(screen.getByRole('dialog', { name: 'Account menu' }));
    expect(menu.getByText('Minh')).toBeTruthy();
    expect(menu.getByText('minh@example.com')).toBeTruthy();
    expect(menu.getByRole('link', { name: 'Settings' }).getAttribute('href')).toBe('/settings');
    expect(menu.getByRole('link', { name: 'Admin' }).getAttribute('href')).toBe('/admin');

    // Close on Escape and return focus.
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('dialog', { name: 'Account menu' })).toBeNull();
    expect(document.activeElement).toBe(button);

    // Close on outside tap/click (pointerdown) and verify compact popover padding.
    await userEvent.click(button);
    const openDialog = screen.getByRole('dialog', { name: 'Account menu' });
    expect(openDialog.className).toContain('p-2');
    expect(openDialog.className).not.toContain('p-4');
    await userEvent.click(screen.getByRole('button', { name: 'Outside' }));
    expect(screen.queryByRole('dialog', { name: 'Account menu' })).toBeNull();

    // Close on route change via navigation link.
    await userEvent.click(button);
    await userEvent.click(within(screen.getByRole('dialog', { name: 'Account menu' })).getByRole('link', { name: 'Settings' }));
    expect(await screen.findByText('Settings route')).toBeTruthy();
    expect(screen.queryByRole('dialog', { name: 'Account menu' })).toBeNull();

    // Sign out works.
    await userEvent.click(button);
    await userEvent.click(within(screen.getByRole('dialog', { name: 'Account menu' })).getByRole('button', { name: 'Sign out' }));
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/'));
    expect(fetchMock).toHaveBeenCalledWith('/auth/logout', { method: 'POST' });
  });

  it('hides Admin for basic users, hides Sign out in dev mode, and reports sign-out errors', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => {
      throw new TypeError('offline');
    }));

    const basic = show({ sub: 'u2', email: 'fan@example.com', role: 'basic' });
    await userEvent.click(screen.getByRole('button', { name: 'Account menu' }));
    const dialog = within(screen.getByRole('dialog', { name: 'Account menu' }));
    expect(dialog.queryByRole('link', { name: 'Admin' })).toBeNull();
    await userEvent.click(dialog.getByRole('button', { name: 'Sign out' }));
    expect((await dialog.findByRole('alert')).textContent).toContain('Could not sign out');
    basic.unmount();

    const dev = show({ sub: 'dev', name: 'Developer', role: 'admin' });
    await userEvent.click(screen.getByRole('button', { name: 'Account menu' }));
    expect(screen.queryByRole('button', { name: 'Sign out' })).toBeNull();
    expect(screen.getByRole('link', { name: 'Admin' })).toBeTruthy();
    dev.unmount();

    show(null);
    await userEvent.click(screen.getByRole('button', { name: 'Account menu' }));
    expect(screen.getByText('Listener')).toBeTruthy();
  });

  it('closes on non-click navigation and stays closed when returning to the original route', async () => {
    function NavHelper() {
      const navigate = useNavigate();
      return (
        <>
          <button type="button" onClick={() => void navigate('/reading')}>
            Push reading
          </button>
          <button type="button" onClick={() => void navigate('/')}>
            Push home
          </button>
        </>
      );
    }
    renderWithProviders(
      <>
        <ProfileMenu me={{ sub: 'u1', name: 'Minh', role: 'basic' }} />
        <NavHelper />
      </>,
      '/',
    );
    await userEvent.click(screen.getByRole('button', { name: 'Account menu' }));
    expect(screen.getByRole('dialog', { name: 'Account menu' })).toBeTruthy();

    await userEvent.click(screen.getByRole('button', { name: 'Push reading' }));
    expect(screen.queryByRole('dialog', { name: 'Account menu' })).toBeNull();

    // Returning to '/' must NOT pop the Account menu back open.
    await userEvent.click(screen.getByRole('button', { name: 'Push home' }));
    expect(screen.queryByRole('dialog', { name: 'Account menu' })).toBeNull();
  });
});

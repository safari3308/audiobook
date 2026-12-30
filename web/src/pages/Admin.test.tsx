import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Outlet, Route, Routes } from 'react-router-dom';
import { activateLocale } from '../i18n';
import { renderAdmin, stubMatchMedia } from '../test/admin';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { ReaderSettingsPage } from './ReaderSettingsPage';

beforeEach(() => activateLocale('en'));
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const studio = (over: object = {}) => ({
  id: 's1', name: 'Mac mini', createdAt: '2026-01-02T10:00:00Z', createdBy: 'Ann', lastUsedAt: '2026-01-03T10:00:00Z', expiresAt: '2026-04-03T10:00:00Z', expired: false, ...over,
});
const none = { studios: [], code: { id: '', state: 'none', secondsLeft: 0 }, sharedToken: false };
const made = { code: 'ABCD-EFGH', id: 'a1', secondsLeft: 300 };

const show = () => renderAdmin('/admin/studios');
const connect = () => screen.findByRole('button', { name: 'Connect a Studio' });

describe('AdminStudiosPage', () => {
  it('explains the steps when nothing is connected', async () => {
    routeFetch({ '/api/admin/studios': none });
    show();
    expect(await screen.findByText('No Studio is connected yet. To connect one:')).toBeTruthy();
    expect(screen.queryByText(/shared publish token/)).toBeNull();
  });

  it('lists the Studios in a desktop table, marks Active/Expired and says that a shared token is accepted', async () => {
    routeFetch({ '/api/admin/studios': { ...none, sharedToken: true, studios: [studio(), studio({ id: 's2', name: 'Old', expired: true })] } });
    show();
    expect(await screen.findByRole('table')).toBeTruthy();
    expect(screen.getByText('Mac mini')).toBeTruthy();
    expect(screen.getByText('Active')).toBeTruthy();
    expect(screen.getByText('Expired')).toBeTruthy();
    expect(screen.getByText(/shared publish token/)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Remove Old' })).toBeTruthy();
    expect(screen.getAllByText(/Connected on Jan 2, 2026 by Ann/)).toHaveLength(2);
  });

  it('renders Connected Studios as cards on mobile (< 1024 px)', async () => {
    stubMatchMedia(false);
    routeFetch({ '/api/admin/studios': { ...none, studios: [studio(), studio({ id: 's2', name: 'Old', expired: true })] } });
    show();
    expect(await screen.findByText('Mac mini')).toBeTruthy();
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.getByText('Active')).toBeTruthy();
    expect(screen.getByText('Expired')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Revoke Mac mini' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Remove Old' })).toBeTruthy();
  });

  it('revokes after a confirmation and removes an expired one at once', async () => {
    let studios = [studio(), studio({ id: 's2', name: 'Old', expired: true })];
    const fetch = routeFetch({
      '/api/admin/studios': () => ({ ...none, studios }),
      'DELETE /api/admin/studios/s1': () => {
        studios = studios.filter((s) => s.id !== 's1');
        return 204;
      },
      'DELETE /api/admin/studios/s2': () => {
        studios = [];
        return 204;
      },
    });
    show();
    await userEvent.click(await screen.findByRole('button', { name: 'Revoke Mac mini' }));
    const dialog = within(screen.getByRole('alertdialog'));
    expect(document.activeElement).toBe(dialog.getByRole('button', { name: 'Cancel' }));
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Revoke Mac mini' }));
    await userEvent.keyboard('{Enter}');
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Revoke' }));
    await waitFor(() => expect(screen.queryByText('Mac mini')).toBeNull());
    expect(document.activeElement).toBe(screen.getByRole('heading', { name: 'Connected Studios' }));

    await userEvent.click(screen.getByRole('button', { name: 'Remove Old' }));
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(await screen.findByText(/No Studio is connected yet/)).toBeTruthy();
    expect(fetch).toHaveBeenCalledWith('/api/admin/studios/s2', { method: 'DELETE' });
  });

  it('says when something did not work', async () => {
    routeFetch({ '/api/admin/studios': none });
    show();
    await userEvent.click(await connect());
    expect(await screen.findByText('That did not work. Try again.')).toBeTruthy();
  });

  it('shows the code, copies it and follows what becomes of it', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let code = { id: 'a1', state: 'active', secondsLeft: 300 };
    routeFetch({ '/api/admin/studios': () => ({ ...none, code }), 'POST /api/admin/pairing-code': made });
    const writeText = vi.fn(async () => {});
    show();
    fireEvent.click(await connect());
    expect(await screen.findByText('ABCD-EFGH')).toBeTruthy();
    expect(screen.getByText('Time left: 5:00')).toBeTruthy();
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    fireEvent.click(screen.getByRole('button', { name: 'Copy code' }));
    expect(await screen.findByText('Copied.')).toBeTruthy();
    expect(writeText).toHaveBeenCalledWith('ABCD-EFGH');
    writeText.mockRejectedValueOnce(new Error('no'));
    fireEvent.click(screen.getByRole('button', { name: 'Copy code' }));
    expect(await screen.findByText('Could not copy. Type the code instead.')).toBeTruthy();

    await act(() => vi.advanceTimersByTimeAsync(2000));
    expect(screen.getByText('Time left: 4:58')).toBeTruthy();
    code = { id: 'a1', state: 'cancelled', secondsLeft: 0 };
    await act(() => vi.advanceTimersByTimeAsync(3000));
    expect(await screen.findByText('Cancelled after wrong tries. Create a new code.')).toBeTruthy();
    expect(screen.queryByText('ABCD-EFGH')).toBeNull();
  });

  it.each([
    [{ id: 'a1', state: 'used' }, /A Studio is now connected/],
    [{ id: 'a1', state: 'expired' }, /This code has expired/],
    [{ id: 'b2', state: 'active' }, /A newer code was created/],
  ])('says what became of the code: %o', async (state, words) => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    routeFetch({ '/api/admin/studios': { ...none, code: { ...state, secondsLeft: 100 } }, 'POST /api/admin/pairing-code': made });
    show();
    fireEvent.click(await connect());
    expect(await screen.findByText(words)).toBeTruthy();
  });

  it('drops a code that Hosting forgot in a restart', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let code = { id: 'a1', state: 'active', secondsLeft: 300 };
    routeFetch({ '/api/admin/studios': () => ({ ...none, code }), 'POST /api/admin/pairing-code': made });
    show();
    fireEvent.click(await connect());
    await screen.findByText('ABCD-EFGH');
    code = { id: '', state: 'none', secondsLeft: 0 };
    await act(() => vi.advanceTimersByTimeAsync(3000));
    expect(await screen.findByText('This code no longer works. Create a new one.')).toBeTruthy();
    expect(screen.queryByText('ABCD-EFGH')).toBeNull();
  });

  it('pays no heed to an answer asked for before the code was made', async () => {
    let answer: (value: Response) => void = () => {};
    let calls = 0;
    const json = (body: unknown) => new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } });
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init?: RequestInit) => {
        if (url === '/api/me') return new Response(null, { status: 404 });
        if (url === '/api/admin/books') return json({ books: [] });
        if (url === '/api/admin/storages') return json({ storages: [] });
        if (url === '/api/admin/storage-kinds') return json({ kinds: [] });
        if (init?.method === 'POST') return json(url.endsWith('pairing-code') && calls > 1 ? { ...made, id: 'b2', code: 'WXYZ-2345' } : made);
        calls++;
        // The first poll of the first code is slow; it arrives after the second code was made.
        if (calls === 3) return new Promise<Response>((resolve) => (answer = resolve));
        // The one asked for after the second code has not answered yet.
        if (calls > 3) return new Promise<Response>(() => {});
        return json({ ...none, code: { id: calls === 2 ? 'a1' : '', state: calls > 1 ? 'active' : 'none', secondsLeft: 300 } });
      }),
    );
    show();
    fireEvent.click(await connect());
    await screen.findByText('ABCD-EFGH');
    await act(() => vi.advanceTimersByTimeAsync(3000));
    fireEvent.click(screen.getByRole('button', { name: 'Connect a Studio' }));
    await screen.findByText('WXYZ-2345');
    await act(async () => answer(json({ ...none, code: { id: 'a1', state: 'active', secondsLeft: 297 } })));
    expect(screen.getByText('WXYZ-2345')).toBeTruthy();
    expect(screen.queryByText(/A newer code was created/)).toBeNull();
  });

  it('lets the code expire by itself', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    routeFetch({ '/api/admin/studios': { ...none, code: { id: 'a1', state: 'active', secondsLeft: 2 } }, 'POST /api/admin/pairing-code': { ...made, secondsLeft: 2 } });
    show();
    fireEvent.click(await connect());
    await screen.findByText('ABCD-EFGH');
    await act(() => vi.advanceTimersByTimeAsync(3000));
    expect(screen.getByText(/This code has expired/)).toBeTruthy();
  });

  it('tells a reloaded page that the last code was cancelled', async () => {
    routeFetch({ '/api/admin/studios': { ...none, code: { id: 'c3', state: 'cancelled', secondsLeft: 0 } } });
    show();
    expect(await screen.findByText('Cancelled after wrong tries. Create a new code.')).toBeTruthy();
  });

  it('is for an Admin only', async () => {
    routeFetch({ '/api/admin/studios': 403 });
    show();
    expect(await screen.findByText('Only an Admin can open this page.')).toBeTruthy();
  });

  it('says when the server cannot be asked', async () => {
    routeFetch({ '/api/admin/studios': 500 });
    show();
    expect(await screen.findByText('Could not reach the server.')).toBeTruthy();
  });

  it('is linked from Settings for an Admin only', () => {
    const settings = (role: string) =>
      renderWithProviders(
        <Routes>
          <Route element={<Outlet context={{ me: { sub: 'u', role } }} />}>
            <Route index element={<ReaderSettingsPage locale="en" onLocaleChange={() => {}} />} />
          </Route>
        </Routes>,
      );
    const basic = settings('basic');
    expect(screen.queryByRole('link', { name: /Admin/ })).toBeNull();
    basic.unmount();
    settings('admin');
    expect(screen.getByRole('link', { name: /Admin/ }).getAttribute('href')).toBe('/admin');
  });
});

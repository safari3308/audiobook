import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from './i18n';
import { mockInfo, renderWithProviders, routeFetch } from './test/helpers';
import App from './App';

beforeEach(() => {
  localStorage.clear();
  activateLocale('en');
});
afterEach(() => vi.unstubAllGlobals());

const hostingRoutes = () => routeFetch({ '/api/info': { name: 'audiobook', version: '1', mode: 'hosting' }, '/api/library': [] });

describe('App', () => {
  it('shows a loading state first', () => {
    vi.stubGlobal('fetch', vi.fn(() => new Promise(() => {})));
    renderWithProviders(<App />);
    expect(screen.getByRole('status').textContent).toContain('Loading');
  });

  it('shows an error when the server is unreachable', async () => {
    mockInfo({}, 500);
    renderWithProviders(<App />);
    expect((await screen.findByRole('alert')).textContent).toContain('Could not reach the server.');
  });

  it('renders the Hosting shell with bottom navigation', async () => {
    hostingRoutes();
    renderWithProviders(<App />);
    expect(await screen.findByRole('heading', { name: 'Audiobook' })).toBeTruthy();
    const nav = screen.getByRole('navigation', { name: 'Primary' });
    expect(nav.textContent).toContain('Library');
    expect(nav.textContent).toContain('Downloads');
    expect(await screen.findByText('No books yet. Publish a book from Studio and it will appear here.')).toBeTruthy();
  });

  it('navigates between Hosting pages', async () => {
    hostingRoutes();
    renderWithProviders(<App />);
    await userEvent.click(await screen.findByRole('button', { name: 'Account menu' }));
    await userEvent.click(await screen.findByRole('link', { name: /Settings/ }));
    expect(await screen.findByRole('heading', { name: 'Settings', level: 2 })).toBeTruthy();
  });

  it('redirects unknown Hosting routes home', async () => {
    hostingRoutes();
    renderWithProviders(<App />, '/nope');
    expect(await screen.findByText('No books yet. Publish a book from Studio and it will appear here.')).toBeTruthy();
  });

  it('opens Hosting offline once this device has used it', async () => {
    localStorage.setItem('audiobook.mode', 'hosting');
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('Failed to fetch'); }));
    renderWithProviders(<App />);
    expect(await screen.findByRole('navigation', { name: 'Primary' })).toBeTruthy();
  });

  it('renders the Studio shell without bottom navigation', async () => {
    routeFetch({ '/api/info': { mode: 'studio' }, '/api/studio/books': [] });
    renderWithProviders(<App />, '/anything');
    expect(await screen.findByRole('heading', { name: 'Audiobook Studio' })).toBeTruthy();
    expect(await screen.findByText('No books yet')).toBeTruthy();
    expect(screen.queryByRole('navigation', { name: 'Primary' })).toBeNull();
  });

  it('switches the UI language to Vietnamese', async () => {
    hostingRoutes();
    renderWithProviders(<App />, '/settings');
    await userEvent.click(await screen.findByRole('button', { name: 'Tiếng Việt' }));
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Sách nói' })).toBeTruthy());
    expect(localStorage.getItem('audiobook:ui-locale')).toBe('vi');
  });
});

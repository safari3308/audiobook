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
    mockInfo({ name: 'audiobook', version: '1', mode: 'hosting' });
    renderWithProviders(<App />);
    expect(await screen.findByRole('heading', { name: 'Audiobook' })).toBeTruthy();
    const nav = screen.getByRole('navigation', { name: 'Primary' });
    expect(nav.textContent).toContain('Library');
    expect(nav.textContent).toContain('Downloads');
    expect(screen.getByText('Published books will appear here.')).toBeTruthy();
  });

  it('navigates between Hosting pages', async () => {
    mockInfo({ mode: 'hosting' });
    renderWithProviders(<App />);
    await userEvent.click(await screen.findByRole('link', { name: /Settings/ }));
    expect(await screen.findByRole('heading', { name: 'Settings', level: 2 })).toBeTruthy();
  });

  it('redirects unknown Hosting routes home', async () => {
    mockInfo({ mode: 'hosting' });
    renderWithProviders(<App />, '/nope');
    expect(await screen.findByText('Published books will appear here.')).toBeTruthy();
  });

  it('renders the Studio shell without bottom navigation', async () => {
    routeFetch({ '/api/info': { mode: 'studio' }, '/api/studio/books': [] });
    renderWithProviders(<App />, '/anything');
    expect(await screen.findByRole('heading', { name: 'Audiobook Studio' })).toBeTruthy();
    expect(await screen.findByText('No books yet. Import one to get started.')).toBeTruthy();
    expect(screen.queryByRole('navigation', { name: 'Primary' })).toBeNull();
  });

  it('switches the UI language to Vietnamese', async () => {
    mockInfo({ mode: 'hosting' });
    renderWithProviders(<App />);
    await userEvent.click(await screen.findByRole('button', { name: 'Tiếng Việt' }));
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Sách nói' })).toBeTruthy());
    expect(localStorage.getItem('audiobook:ui-locale')).toBe('vi');
  });
});

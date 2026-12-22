import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, screen } from '@testing-library/react';
import { AboutBook } from '../components/AboutBook';
import { activateLocale } from '../i18n';
import { renderWithProviders } from '../test/helpers';

beforeEach(() => activateLocale('en'));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('About this Book', () => {
  it('shows the credits as plain text with nothing to click', () => {
    const credits = '<img src=x onerror=alert(1)>\nhttps://example.com 0900 000 000';
    const { container } = renderWithProviders(
      <AboutBook book={{ author: 'Mẫu', contributors: [{ name: '<b>Lê</b>', role: 'trl' }, { name: 'X', role: 'unknown' }], credits }} />,
    );
    expect(container.querySelector('details')!.open).toBe(false);
    expect(screen.getByText('<b>Lê</b>')).toBeTruthy();
    expect(screen.getByText('Translator')).toBeTruthy();
    expect(screen.getByText('Contributor')).toBeTruthy();
    expect(container.querySelectorAll('a, img, b')).toHaveLength(0);
    expect(container.querySelector('p')!.textContent).toBe(credits);
  });

  // jsdom lays nothing out, so this holds the classes that keep a long unbroken link from widening the phone page.
  it('lets long values break anywhere', () => {
    const { container } = renderWithProviders(<AboutBook book={{ author: 'Mẫu', contributors: [{ name: 'Lê', role: 'trl' }], credits: 'https://example.com/a/very/long/path' }} />);
    for (const el of container.querySelectorAll('dd, p')) expect(el.classList).toContain('wrap-anywhere');
  });

  it('is left out when there is nothing beyond the author, as in Books published before', () => {
    const { container } = renderWithProviders(<AboutBook book={{ author: 'Mẫu' }} />);
    expect(container.textContent).toBe('');
  });
});

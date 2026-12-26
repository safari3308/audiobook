import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen } from '@testing-library/react';
import { Link, Route, Routes } from 'react-router-dom';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '../test/helpers';
import { BottomNav } from './BottomNav';
import { BottomStack } from './BottomStack';

let y = 0;
/** The Listener scrolls: something is touched or turned, and the page moves. */
function scrollTo(to: number, input = true) {
  y = to;
  if (input) fireEvent.wheel(window);
  act(() => void window.dispatchEvent(new Event('scroll')));
}
const stack = () => screen.getByRole('navigation', { name: 'Primary' }).parentElement!.parentElement!.parentElement!;
const away = () => stack().style.transform !== '';

beforeEach(() => {
  y = 0;
  vi.spyOn(window, 'scrollY', 'get').mockImplementation(() => y);
  Object.defineProperty(document.documentElement, 'scrollHeight', { configurable: true, value: 3000 });
});
afterEach(() => {
  vi.restoreAllMocks();
  delete (document.documentElement as { scrollHeight?: number }).scrollHeight;
});

const show = () =>
  renderWithProviders(
    <>
      <Routes>
        <Route path="/" element={<Link to="/other">On</Link>} />
        <Route path="/other" element={<p>Other</p>} />
      </Routes>
      <BottomStack navigation={<BottomNav />}>{null}</BottomStack>
      <button type="button">Elsewhere</button>
    </>
  );

describe('BottomStack', () => {
  it('slides away on the way down and back on the way up', () => {
    show();
    scrollTo(100);
    expect(away()).toBe(true);
    expect(stack().style.transform).toContain('safe-area-inset-bottom');
    expect(stack().className).toContain('motion-safe:transition-transform');
    scrollTo(60);
    expect(away()).toBe(false);
  });

  it('shows again when another page opens', async () => {
    show();
    scrollTo(100);
    await userEvent.click(screen.getByRole('link', { name: 'On' }));
    expect(away()).toBe(false);
  });

  it('stays as it is while a question or a sheet is open', () => {
    show();
    const dialog = document.body.appendChild(document.createElement('div'));
    dialog.setAttribute('role', 'dialog');
    scrollTo(100);
    expect(away()).toBe(false);
    dialog.remove();
  });

  it('shows while keyboard focus is in the navigation, and stays after it leaves', async () => {
    show();
    scrollTo(100);
    const links = screen.getAllByRole('link').slice(1);
    act(() => links[0].focus());
    expect(away()).toBe(false);
    scrollTo(200);
    expect(away()).toBe(false);
    act(() => links[1].focus());
    expect(away()).toBe(false);
    act(() => screen.getByRole('button', { name: 'Elsewhere' }).focus());
    scrollTo(300);
    expect(away()).toBe(true);
  });

  it('is not pinned by focus that a tap gave', () => {
    show();
    const link = screen.getByRole('link', { name: 'Library' });
    vi.spyOn(link, 'matches').mockReturnValue(false);
    fireEvent.focus(link);
    scrollTo(100);
    expect(away()).toBe(true);
  });

  it('keeps the safe area below the bar covered, and the hidden navigation out of reach but focusable', () => {
    show();
    const nav = () => screen.getByRole('navigation', { name: 'Primary' }).parentElement!;
    expect(nav().className).not.toContain('opacity-0');
    scrollTo(100);
    expect(nav().className).toContain('opacity-0');
    expect(nav().className).toContain('pointer-events-none');
    expect(nav().parentElement!.className).toContain('bg-surface-low');
    act(() => screen.getByRole('link', { name: 'Library' }).focus());
    expect(nav().className).not.toContain('opacity-0');
  });

  it('does not take the scroll position that Back restores for scrolling', () => {
    show();
    act(() => void window.dispatchEvent(new PopStateEvent('popstate')));
    scrollTo(500, false);
    expect(away()).toBe(false);
    scrollTo(560);
    expect(away()).toBe(true);
  });

  it('changes nothing while keyboard focus is in the navigation, also after it leaves', () => {
    show();
    act(() => screen.getByRole('link', { name: 'Library' }).focus());
    scrollTo(200);
    act(() => screen.getByRole('button', { name: 'Elsewhere' }).focus());
    expect(away()).toBe(false);
  });

  it('tells the page how much room the bars take, and takes it back', () => {
    const { unmount } = show();
    expect(document.documentElement.style.getPropertyValue('--bottom-stack')).toBe('800px');
    expect(document.documentElement.style.getPropertyValue('--bottom-visible')).toBe('800px');
    scrollTo(100);
    // The bar's top is higher than the stack without the navigation, by the safe area below it.
    expect(document.documentElement.style.getPropertyValue('--bottom-visible')).toBe('calc(0px + env(safe-area-inset-bottom))');
    unmount();
    expect(document.documentElement.style.getPropertyValue('--bottom-stack')).toBe('');
  });
});

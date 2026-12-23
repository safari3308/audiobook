import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { I18nProvider } from '@lingui/react';
import { render } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { activateLocale, i18n } from '../i18n';
import { entry } from '../test/fakeEventSource';
import { renderWithProviders } from '../test/helpers';
import { ConsoleList } from './ConsoleList';

beforeEach(() => activateLocale('en'));

const many = (from: number, to: number) => Array.from({ length: to - from + 1 }, (_, i) => entry({ seq: from + i, kind: 'export-cancelled', source: 'export' }));
const none = () => null;

/** jsdom does no layout: a scroller of 400 px over 2,000 px of rows. */
function sized() {
  const el = screen.getByTestId('console-scroller');
  Object.defineProperty(el, 'scrollHeight', { configurable: true, value: 2000 });
  Object.defineProperty(el, 'clientHeight', { configurable: true, value: 400 });
  return el;
}

const view = (entries: ReturnType<typeof many>, visible = true) => (
  <I18nProvider i18n={i18n}>
    <MemoryRouter>
      <ConsoleList entries={entries} visible={visible} chapterTarget={none} />
    </MemoryRouter>
  </I18nProvider>
);

describe('ConsoleList', () => {
  it('draws only a window of 1,000 entries', () => {
    renderWithProviders(<ConsoleList entries={many(1, 1000)} visible chapterTarget={none} />);
    expect(screen.getAllByRole('listitem').length).toBeLessThan(60);
    expect(screen.getAllByRole('listitem')[0].getAttribute('aria-setsize')).toBe('1000');
  });

  it('follows new rows at the end, and counts them when scrolled away', async () => {
    const { rerender } = render(view(many(1, 50)));
    const el = sized();
    rerender(view(many(1, 51)));
    expect(el.scrollTop).toBe(2000); // at the end: it follows
    expect(screen.queryByRole('button', { name: /new entr/ })).toBeNull();

    el.scrollTop = 1600;
    fireEvent.scroll(el); // the end
    // Rows measured taller put the end further away without the author scrolling: it goes on following.
    Object.defineProperty(el, 'scrollHeight', { configurable: true, value: 2040 });
    fireEvent.scroll(el);
    rerender(view(many(1, 52)));
    expect(el.scrollTop).toBe(2040);
    Object.defineProperty(el, 'scrollHeight', { configurable: true, value: 2000 });
    fireEvent.scroll(el);

    el.scrollTop = 100;
    fireEvent.scroll(el);
    rerender(view(many(1, 53)));
    expect(el.scrollTop).not.toBe(2000);
    await userEvent.click(screen.getByRole('button', { name: '1 new entry' }));
    expect(el.scrollTop).toBe(2000);
    expect(screen.queryByRole('button', { name: /new entr/ })).toBeNull();
  });

  it('is not thrown off the end by rows that turn out shorter than estimated', () => {
    const { rerender } = render(view(many(1, 50)));
    const el = sized();
    el.scrollTop = 1600;
    fireEvent.scroll(el);
    // The list shrinks and moves up with it.
    Object.defineProperty(el, 'scrollHeight', { configurable: true, value: 1990 });
    el.scrollTop = 1500;
    fireEvent.scroll(el);
    rerender(view(many(1, 51)));
    expect(el.scrollTop).toBe(1990);
    expect(screen.queryByRole('button', { name: /new entr/ })).toBeNull();
  });

  it('stops following when the wheel goes up or a key goes to an older row', async () => {
    const { rerender } = render(view(many(1, 5)));
    const el = sized();
    fireEvent.wheel(el, { deltaY: -20 });
    rerender(view(many(1, 6)));
    expect(screen.getByRole('button', { name: '1 new entry' })).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: '1 new entry' }));
    document.querySelector<HTMLElement>('[data-row="6"]')!.focus();
    await userEvent.keyboard('{ArrowUp}');
    rerender(view(many(1, 7)));
    expect(screen.getByRole('button', { name: '1 new entry' })).toBeTruthy();
  });

  it('does not take the focus back after a click elsewhere, or after it was hidden', () => {
    const { rerender } = render(view(many(1, 5)));
    const row = () => document.querySelector<HTMLElement>('[data-row="5"]')!;
    row().focus();
    fireEvent.pointerDown(document.body);
    row().blur(); // a click on text moves the focus to the page, with nothing as the next target
    rerender(view(many(1, 6)));
    expect(document.activeElement).toBe(document.body);

    row().focus();
    row().blur();
    rerender(view(many(1, 6), false));
    rerender(view(many(1, 7)));
    expect(document.activeElement).toBe(document.body);
  });

  it('follows again when the rows all fit, since there is nothing left to scroll', () => {
    const { rerender } = render(view(many(1, 50)));
    const el = sized();
    fireEvent.wheel(el, { deltaY: -20 });
    rerender(view(many(1, 51)));
    expect(screen.getByRole('button', { name: '1 new entry' })).toBeTruthy();
    Object.defineProperty(el, 'scrollHeight', { configurable: true, value: 400 });
    rerender(view(many(1, 2)));
    expect(screen.queryByRole('button', { name: /new entr/ })).toBeNull();
    Object.defineProperty(el, 'scrollHeight', { configurable: true, value: 2000 });
    rerender(view(many(1, 60)));
    expect(el.scrollTop).toBe(2000);
  });

  it('takes a drag of the scrollbar as going up also when rows have just arrived', () => {
    const { rerender } = render(view(many(1, 50)));
    const el = sized();
    rerender(view(many(1, 51))); // follows to 2000
    el.scrollTop = 900;
    fireEvent.scroll(el);
    rerender(view(many(1, 52)));
    expect(screen.getByRole('button', { name: /new entr/ })).toBeTruthy();
  });

  it('shows the newest rows again after it was hidden', () => {
    const { rerender } = render(view(many(1, 5), false));
    const el = sized();
    rerender(view(many(1, 6), false));
    expect(el.scrollTop).toBe(0);
    rerender(view(many(1, 6), true));
    expect(el.scrollTop).toBe(2000);
  });

  it('stays on the rows being read when old ones are dropped above', () => {
    const { rerender } = render(view(many(1, 100)));
    const el = sized();
    el.scrollTop = 600;
    fireEvent.scroll(el);
    el.scrollTop = 330;
    fireEvent.scroll(el);
    const before = el.scrollTop;
    rerender(view(many(3, 102)));
    // Two rows of the estimated 32 px are gone above.
    expect(el.scrollTop).toBeLessThan(before);
  });

  it('leads to the Chapter of another Book by its address', async () => {
    const follow = vi.fn((e: { preventDefault: () => void }) => e.preventDefault());
    const open = vi.fn();
    renderWithProviders(
      <ConsoleList
        entries={[entry({ seq: 1, kind: 'split', source: 'text', chapterTitle: 'There', bookId: 'b' }), entry({ seq: 2, kind: 'split', source: 'text', chapterTitle: 'Here' })]}
        visible
        chapterTarget={(e) => (e.seq === 1 ? { to: '/books/b/chapters/c', follow } : { open })}
      />
    );
    const link = screen.getByRole('link', { name: 'There' });
    expect(link.getAttribute('href')).toBe('/books/b/chapters/c');
    await userEvent.click(link);
    await userEvent.click(screen.getByRole('button', { name: 'Here' }));
    expect(follow).toHaveBeenCalled();
    expect(open).toHaveBeenCalled();
  });
});

import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { I18nProvider } from '@lingui/react';
import { i18n } from '@lingui/core';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '../test/helpers';
import type { ChapterStat } from '../api/books';
import { ChapterList } from './ChapterList';

function chapters(n: number): ChapterStat[] {
  return Array.from({ length: n }, (_, i) => ({ id: `c${i + 1}`, title: `Chương ${i + 1}: Đầu Nguồn`, excluded: false, paragraphCount: 1, characterCount: 10 }));
}

const wrap = (ui: React.ReactElement) => (
  <I18nProvider i18n={i18n}>
    <MemoryRouter>{ui}</MemoryRouter>
  </I18nProvider>
);

const original = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'scrollTo');
afterEach(() => {
  if (original) Object.defineProperty(HTMLElement.prototype, 'scrollTo', original);
  else delete (HTMLElement.prototype as { scrollTo?: unknown }).scrollTo;
});

const props = {
  bookId: 'b', selected: new Set<string>(), onSelect: vi.fn(), onOpen: vi.fn(), onPin: vi.fn(),
  actions: (c: ChapterStat) => [{ id: 'x', label: `Do ${c.id}`, onSelect: vi.fn() }],
};

describe('ChapterList (windowed)', () => {
  it('renders only the rows in view for a Book with thousands of Chapters', () => {
    renderWithProviders(<ChapterList {...props} rows={chapters(2010)} />);
    const rows = screen.getAllByRole('listitem');
    expect(rows.length).toBeGreaterThan(5);
    expect(rows.length).toBeLessThan(60);
    expect(screen.getByRole('link', { name: 'Chương 1: Đầu Nguồn' })).toBeTruthy();
    expect(screen.queryByRole('link', { name: 'Chương 2000: Đầu Nguồn' })).toBeNull();
  });

  it('scrolls to the open Chapter\'s row', () => {
    const scrollTo = vi.fn();
    Object.defineProperty(HTMLElement.prototype, 'scrollTo', { configurable: true, value: scrollTo });
    renderWithProviders(<ChapterList {...props} rows={chapters(500)} currentId="c400" />);
    // jsdom has no layout, so the offset is not meaningful here; the real offset was checked in a browser.
    expect(scrollTo).toHaveBeenCalled();
  });

  it('does not scroll again when only the rows shown change', () => {
    const scrollTo = vi.fn();
    Object.defineProperty(HTMLElement.prototype, 'scrollTo', { configurable: true, value: scrollTo });
    const { rerender } = render(wrap(<ChapterList {...props} rows={chapters(500)} currentId="c3" />));
    const calls = scrollTo.mock.calls.length;
    rerender(wrap(<ChapterList {...props} rows={chapters(500).slice(2, 200)} currentId="c3" />));
    expect(scrollTo.mock.calls.length).toBe(calls);
  });

  it('marks the open Chapter', () => {
    renderWithProviders(<ChapterList {...props} rows={chapters(30)} currentId="c3" />);
    const marked = screen.getAllByRole('listitem').filter((li) => li.getAttribute('aria-current') === 'true');
    expect(marked).toHaveLength(1);
    expect(marked[0].textContent).toContain('Chương 3');
  });

  it('has one checkbox per row, for selecting, and tells when Shift was held', () => {
    const onSelect = vi.fn();
    renderWithProviders(<ChapterList {...props} onSelect={onSelect} selected={new Set(['c2'])} rows={chapters(3)} />);
    const boxes = screen.getAllByRole('checkbox') as HTMLInputElement[];
    expect(boxes.map((b) => b.checked)).toEqual([false, true, false]);
    fireEvent.click(boxes[0]);
    fireEvent.click(boxes[2], { shiftKey: true });
    expect(onSelect.mock.calls).toEqual([['c1', false], ['c3', true]]);
  });

  it('says the state of each row: failed with its reason, left out, and the gap before it', () => {
    const narration = new Map([['c1', { id: 'c1', state: 'failed' as const, parts: 0, durationSeconds: 0, error: 'engine exploded' }]]);
    const rows = chapters(4);
    rows[1].excluded = true;
    const gaps = { count: 2, before: new Map([['c3', { from: 5, to: 5 }], ['c4', { from: 7, to: 9 }]]), after: new Map() };
    renderWithProviders(<ChapterList {...props} rows={rows} narration={narration} gaps={gaps as never} />);
    // The dot is hidden under the mouse, so the row's title says the state and the reason.
    expect(screen.getByRole('link', { name: rows[0].title }).getAttribute('title')).toBe(`${rows[0].title}\nFailed: engine exploded`);
    expect(screen.getByRole('link', { name: rows[1].title }).getAttribute('title')).toBe(`${rows[1].title}\nLeave out`);
    expect(screen.getByRole('link', { name: rows[2].title }).getAttribute('title')).toBe(`${rows[2].title}\nNot narrated`);
    expect(screen.getAllByText('Not narrated')).toHaveLength(2); // for screen readers, where the text on the right does not say it
    expect(screen.getByText('Failed').className).toContain('pointer-events-none'); // it lies over the menu button
    expect(screen.getByText('Leave out')).toBeTruthy();
    expect(screen.getByText('Missing 5')).toBeTruthy();
    expect(screen.getByText('Missing 7–9')).toBeTruthy();
  });

  it('opens and pins from the title, leaves modified clicks to the browser and pins nothing from the buttons', async () => {
    const onOpen = vi.fn();
    const onPin = vi.fn();
    renderWithProviders(<ChapterList {...props} onOpen={onOpen} onPin={onPin} rows={chapters(2)} />);
    const link = screen.getByRole('link', { name: /Chương 2/ });
    fireEvent.click(link, { ctrlKey: true });
    expect(onOpen).not.toHaveBeenCalled();
    await userEvent.dblClick(link);
    expect(onOpen).toHaveBeenCalledWith('c2');
    expect(onPin).toHaveBeenCalledWith('c2');
    onPin.mockClear();
    await userEvent.dblClick(screen.getByRole('button', { name: 'Actions for Chương 1: Đầu Nguồn' }));
    expect(onPin).not.toHaveBeenCalled();
  });

  it('keeps the focus in the list when the focused row leaves it', () => {
    const { rerender } = render(wrap(<ChapterList {...props} rows={chapters(3)} />));
    screen.getByRole('link', { name: /Chương 2/ }).focus();
    rerender(wrap(<ChapterList {...props} rows={chapters(1)} />));
    expect(document.activeElement).toBe(screen.getByTestId('chapter-scroller'));
  });
});

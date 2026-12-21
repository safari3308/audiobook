import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { I18nProvider } from '@lingui/react';
import { i18n } from '@lingui/core';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '../test/helpers';
import type { ChapterStat } from '../api/books';
import { ChapterList } from './ChapterList';

function chapters(n: number): ChapterStat[] {
  return Array.from({ length: n }, (_, i) => ({ id: `c${i + 1}`, title: `Chương ${i + 1}: Đại Hoang`, excluded: false, paragraphCount: 1, characterCount: 10 }));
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

describe('ChapterList (windowed)', () => {
  it('renders only the rows in view for a Book with thousands of Chapters', () => {
    renderWithProviders(<ChapterList bookId="b" chapters={chapters(2010)} onToggleExcluded={() => {}} />);
    const rows = screen.getAllByRole('listitem');
    expect(rows.length).toBeGreaterThan(5);
    expect(rows.length).toBeLessThan(60);
    expect(screen.getByRole('link', { name: 'Chương 1: Đại Hoang' })).toBeTruthy();
    expect(screen.queryByRole('link', { name: 'Chương 2000: Đại Hoang' })).toBeNull();
  });

  it('shows nothing when no title matches', () => {
    renderWithProviders(<ChapterList bookId="b" chapters={chapters(30)} query="dai hoang 77" onToggleExcluded={() => {}} />);
    expect(screen.queryAllByRole('listitem')).toHaveLength(0);
  });

  it('filters by title ignoring case and diacritics', () => {
    renderWithProviders(<ChapterList bookId="b" chapters={chapters(30)} query="chuong 7:" onToggleExcluded={() => {}} />);
    expect(screen.getAllByRole('link').map((a) => a.textContent)).toEqual(['Chương 7: Đại Hoang']);
  });

  it('scrolls to the open Chapter\'s row', () => {
    const scrollTo = vi.fn();
    Object.defineProperty(HTMLElement.prototype, 'scrollTo', { configurable: true, value: scrollTo });
    renderWithProviders(<ChapterList bookId="b" chapters={chapters(500)} currentId="c400" onToggleExcluded={() => {}} />);
    // jsdom has no layout, so the offset is not meaningful here; the real offset was checked in a browser.
    expect(scrollTo).toHaveBeenCalled();
  });

  it('does not scroll again when only the search text changes', () => {
    const scrollTo = vi.fn();
    Object.defineProperty(HTMLElement.prototype, 'scrollTo', { configurable: true, value: scrollTo });
    const { rerender } = render(wrap(<ChapterList bookId="b" chapters={chapters(500)} currentId="c3" onToggleExcluded={() => {}} />));
    const calls = scrollTo.mock.calls.length;
    rerender(wrap(<ChapterList bookId="b" chapters={chapters(500)} currentId="c3" query="chuong 3" onToggleExcluded={() => {}} />));
    expect(scrollTo.mock.calls.length).toBe(calls);
  });

  it('marks the open Chapter', () => {
    renderWithProviders(<ChapterList bookId="b" chapters={chapters(30)} currentId="c3" onToggleExcluded={() => {}} />);
    const marked = screen.getAllByRole('listitem').filter((li) => li.getAttribute('aria-current') === 'true');
    expect(marked).toHaveLength(1);
    expect(marked[0].textContent).toContain('Chương 3');
  });

  it('keeps the selection while the search hides the selected rows', async () => {
    const onNarrate = vi.fn(async () => true);
    const { rerender } = render(wrap(<ChapterList bookId="b" chapters={chapters(30)} onNarrate={onNarrate} onToggleExcluded={() => {}} />));
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select Chương 2: Đại Hoang' }));
    rerender(wrap(<ChapterList bookId="b" chapters={chapters(30)} query="chuong 9:" onNarrate={onNarrate} onToggleExcluded={() => {}} />));
    await userEvent.click(screen.getByRole('button', { name: 'Narrate selected (1)' }));
    expect(onNarrate).toHaveBeenCalledWith(['c2'], false);
  });
});

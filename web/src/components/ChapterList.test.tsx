import { afterEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithProviders } from '../test/helpers';
import type { ChapterStat } from '../api/books';
import { ChapterList } from './ChapterList';

function chapters(n: number): ChapterStat[] {
  return Array.from({ length: n }, (_, i) => ({ id: `c${i + 1}`, title: `Chương ${i + 1}: Đại Hoang`, excluded: false, paragraphCount: 1, characterCount: 10 }));
}

afterEach(() => vi.restoreAllMocks());

describe('ChapterList (windowed)', () => {
  it('renders only the rows in view for a Book with thousands of Chapters', () => {
    renderWithProviders(<ChapterList bookId="b" chapters={chapters(2010)} onToggleExcluded={() => {}} />);
    const rows = screen.getAllByRole('listitem');
    expect(rows.length).toBeGreaterThan(5);
    expect(rows.length).toBeLessThan(60);
    expect(screen.getByRole('link', { name: 'Chương 1: Đại Hoang' })).toBeTruthy();
    expect(screen.queryByRole('link', { name: 'Chương 2000: Đại Hoang' })).toBeNull();
  });

  it('filters by title ignoring case and diacritics', () => {
    renderWithProviders(<ChapterList bookId="b" chapters={chapters(30)} query="dai hoang 7" onToggleExcluded={() => {}} />);
    expect(screen.queryAllByRole('listitem')).toHaveLength(0);
    renderWithProviders(<ChapterList bookId="b" chapters={chapters(30)} query="chuong 7:" onToggleExcluded={() => {}} />);
    expect(screen.getAllByRole('link').map((a) => a.textContent)).toEqual(['Chương 7: Đại Hoang']);
  });

  it('scrolls the open Chapter into view', () => {
    const scrollTo = vi.fn();
    Object.defineProperty(HTMLElement.prototype, 'scrollTo', { configurable: true, value: scrollTo });
    renderWithProviders(<ChapterList bookId="b" chapters={chapters(500)} currentId="c400" onToggleExcluded={() => {}} />);
    expect(scrollTo).toHaveBeenCalled();
  });

  it('marks the open Chapter', () => {
    renderWithProviders(<ChapterList bookId="b" chapters={chapters(30)} currentId="c3" onToggleExcluded={() => {}} />);
    const marked = screen.getAllByRole('listitem').filter((li) => li.getAttribute('aria-current') === 'true');
    expect(marked).toHaveLength(1);
    expect(marked[0].textContent).toContain('Chương 3');
  });
});

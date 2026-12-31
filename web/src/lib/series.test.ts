import { describe, expect, it } from 'vitest';
import {
  booksInSeries,
  formatSeriesLabel,
  groupBooksBySeries,
  listSeriesNames,
  normalizeSeriesName,
  parseSeriesIndex,
  seriesNeighbors,
  sortSeriesBooks,
} from './series';

describe('series helpers', () => {
  it('normalizes and formats series labels', () => {
    expect(normalizeSeriesName('  Dune  ')).toBe('Dune');
    expect(normalizeSeriesName(undefined)).toBe('');
    expect(formatSeriesLabel('', 1)).toBe('');
    expect(formatSeriesLabel('   ', 2)).toBe('');
    expect(formatSeriesLabel('Dune', 0)).toBe('Dune');
    expect(formatSeriesLabel('Dune', undefined)).toBe('Dune');
    expect(formatSeriesLabel('Dune', 1)).toBe('Dune #1');
    expect(formatSeriesLabel('  Dune ', 0.5)).toBe('Dune #0.5');
    expect(formatSeriesLabel('Dune', Number.NaN)).toBe('Dune');
  });

  it('parses series index inputs safely', () => {
    expect(parseSeriesIndex('')).toEqual({ value: 0, valid: true });
    expect(parseSeriesIndex('  ')).toEqual({ value: 0, valid: true });
    expect(parseSeriesIndex('0')).toEqual({ value: 0, valid: true });
    expect(parseSeriesIndex('0.5')).toEqual({ value: 0.5, valid: true });
    expect(parseSeriesIndex('12')).toEqual({ value: 12, valid: true });
    expect(parseSeriesIndex('.5')).toEqual({ value: 0.5, valid: true });
    expect(parseSeriesIndex('-1')).toEqual({ value: 0, valid: false });
    expect(parseSeriesIndex('NaN')).toEqual({ value: 0, valid: false });
    expect(parseSeriesIndex('Infinity')).toEqual({ value: 0, valid: false });
    expect(parseSeriesIndex('1e309')).toEqual({ value: 0, valid: false });
    expect(parseSeriesIndex('abc')).toEqual({ value: 0, valid: false });
  });

  const sample = [
    { id: 'b2', title: 'Book Two', series: 'Saga', seriesIndex: 2 },
    { id: 'b0', title: 'Prelude', series: 'Saga', seriesIndex: 0.5 },
    { id: 'b1b', title: 'Beta', series: 'Saga', seriesIndex: 1 },
    { id: 'b1a', title: 'Alpha', series: 'Saga', seriesIndex: 1 },
    { id: 'other', title: 'Standalone' },
    { id: 'a1', title: 'First', series: 'Arc', seriesIndex: 1 },
  ];

  it('sorts and filters books in a series', () => {
    expect(sortSeriesBooks(sample.slice(0, 4)).map((b) => b.id)).toEqual(['b0', 'b1a', 'b1b', 'b2']);
    expect(booksInSeries(sample, '  Saga ').map((b) => b.id)).toEqual(['b0', 'b1a', 'b1b', 'b2']);
    expect(booksInSeries(sample, '')).toEqual([]);
    expect(booksInSeries(sample, 'Missing')).toEqual([]);
  });

  it('computes previous and next neighbors in a series', () => {
    expect(seriesNeighbors(sample, sample[1])).toEqual({ prev: null, next: sample[3] });
    expect(seriesNeighbors(sample, sample[3])).toEqual({ prev: sample[1], next: sample[2] });
    expect(seriesNeighbors(sample, sample[0])).toEqual({ prev: sample[2], next: null });
    expect(seriesNeighbors(sample, sample[4])).toEqual({ prev: null, next: null });
    expect(seriesNeighbors(sample, { id: 'missing', title: 'X', series: 'Saga', seriesIndex: 9 })).toEqual({
      prev: null,
      next: null,
    });
  });

  it('lists and groups series names with ungrouped last', () => {
    expect(listSeriesNames(sample)).toEqual(['Arc', 'Saga']);
    const groups = groupBooksBySeries(sample);
    expect(groups.map((g) => g.series)).toEqual(['Arc', 'Saga', '']);
    expect(groups[1].books.map((b) => b.id)).toEqual(['b0', 'b1a', 'b1b', 'b2']);
    expect(groups[2].books.map((b) => b.id)).toEqual(['other']);
  });
});

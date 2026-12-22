import { describe, expect, it } from 'vitest';
import { neighbourRow, selectRange, toggleOne } from './selection';

const rows = ['a', 'b', 'c', 'd'];

describe('selection', () => {
  it('toggles one without touching the given set', () => {
    const start = new Set(['a']);
    expect([...toggleOne(start, 'b')]).toEqual(['a', 'b']);
    expect([...toggleOne(start, 'a')]).toEqual([]);
    expect([...start]).toEqual(['a']);
  });

  it('selects and deselects a range in either direction', () => {
    expect([...selectRange(new Set(), rows, 'c', 'a', true)]).toEqual(['a', 'b', 'c']);
    expect([...selectRange(new Set(rows), rows, 'b', 'd', false)]).toEqual(['a']);
  });

  it('changes only the row itself without a usable anchor', () => {
    expect([...selectRange(new Set(), rows, null, 'c', true)]).toEqual(['c']);
    expect([...selectRange(new Set(), rows, 'hidden', 'c', true)]).toEqual(['c']);
  });
});

describe('neighbourRow', () => {
  it('steps over the rows shown and stops at the ends', () => {
    expect(neighbourRow(rows, ['a', 'c'], 'a', 1)).toBe('c');
    expect(neighbourRow(rows, ['a', 'c'], 'c', 1)).toBeNull();
    expect(neighbourRow(rows, ['a', 'c'], 'a', -1)).toBeNull();
  });

  it('starts from the place in the Book when the open chapter is hidden, and at the top when none is open', () => {
    expect(neighbourRow(rows, ['a', 'd'], 'b', 1)).toBe('d');
    expect(neighbourRow(rows, ['a', 'd'], 'b', -1)).toBe('a');
    expect(neighbourRow(rows, ['a'], 'b', 1)).toBeNull();
    expect(neighbourRow(rows, ['b', 'c'], undefined, 1)).toBe('b');
    expect(neighbourRow(rows, [], 'a', 1)).toBeNull();
  });
});

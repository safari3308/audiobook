import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { rememberFind } from '../lib/chapterSearch';
import { useChapterFind } from './useChapterFind';

const TEXTS = ['Alpha one', 'Beta two', 'Alpha three', 'Gamma four'];

describe('useChapterFind', () => {
  beforeEach(() => {
    rememberFind('b-find', { pattern: '', open: false });
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('matches synchronously when debounceMs is 0', () => {
    const { result } = renderHook(() => useChapterFind('b-find', TEXTS));
    act(() => result.current.show());
    act(() => result.current.setPattern('alpha'));

    expect(result.current.pattern).toBe('alpha');
    expect(result.current.matches).toEqual([0, 2]);
    expect(result.current.active).toBe(0);
  });

  it('updates input immediately, debounces matching, resets step, and bumps reveal', () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useChapterFind('b-find', TEXTS, true, 150));

    act(() => result.current.show());
    const revealAfterShow = result.current.reveal;

    act(() => result.current.setPattern('alpha'));
    expect(result.current.pattern).toBe('alpha');
    expect(result.current.matches).toEqual([]);
    expect(result.current.re).toBeNull();

    // Updating before 150ms cancels the previous timer.
    act(() => vi.advanceTimersByTime(100));
    act(() => result.current.setPattern('beta'));
    expect(result.current.pattern).toBe('beta');
    expect(result.current.matches).toEqual([]);

    act(() => vi.advanceTimersByTime(149));
    expect(result.current.matches).toEqual([]);

    act(() => vi.advanceTimersByTime(1));
    expect(result.current.matches).toEqual([1]);
    expect(result.current.active).toBe(1);
    expect(result.current.current).toBe(0);
    expect(result.current.reveal).toBeGreaterThan(revealAfterShow);

    // Stepping moves current match; typing a new pattern resets step back to 0 when debounced.
    act(() => result.current.setPattern('alpha'));
    act(() => vi.advanceTimersByTime(150));
    expect(result.current.matches).toEqual([0, 2]);
    act(() => result.current.step(1));
    expect(result.current.current).toBe(1);
    expect(result.current.active).toBe(2);

    const revealBeforeNextPattern = result.current.reveal;
    act(() => result.current.setPattern('alpha '));
    act(() => vi.advanceTimersByTime(150));
    expect(result.current.current).toBe(0);
    expect(result.current.active).toBe(0);
    expect(result.current.reveal).toBeGreaterThan(revealBeforeNextPattern);
  });

  it('clears matches immediately when pattern is emptied while debouncing', () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useChapterFind('b-find', TEXTS, true, 150));

    act(() => result.current.show());
    act(() => result.current.setPattern('alpha'));
    act(() => vi.advanceTimersByTime(150));
    expect(result.current.matches).toEqual([0, 2]);

    act(() => result.current.setPattern(''));
    expect(result.current.pattern).toBe('');
    expect(result.current.matches).toEqual([]);
    expect(result.current.re).toBeNull();
    expect(result.current.active).toBeNull();
  });

  it('clears stale matches when switching back to a blank pattern before a new query', () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useChapterFind('b-find', TEXTS, true, 150));

    act(() => result.current.show());
    act(() => result.current.setPattern('alpha'));
    act(() => vi.advanceTimersByTime(150));
    expect(result.current.matches).toEqual([0, 2]);

    act(() => result.current.setPattern(''));
    act(() => result.current.setPattern('gamma'));
    // Must not flash stale 'alpha' matches while 'gamma' is waiting on debounce.
    expect(result.current.matches).toEqual([]);

    act(() => vi.advanceTimersByTime(150));
    expect(result.current.matches).toEqual([3]);
  });

  it('does not compile or match while closed', () => {
    const { result } = renderHook(() => useChapterFind('b-find', TEXTS, true, 150));
    act(() => result.current.setPattern('alpha'));
    expect(result.current.matches).toEqual([]);
    expect(result.current.re).toBeNull();
  });
});

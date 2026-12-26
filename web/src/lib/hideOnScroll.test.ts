import { describe, expect, it } from 'vitest';
import { afterScroll, shownAt, type HideState, type Scroll } from './hideOnScroll';

/** Scrolls through the positions, on a page that scrolls as far as 1000. */
const scroll = (from: HideState, ys: number[], more: Partial<Scroll> = {}) =>
  ys.reduce((state, y) => afterScroll(state, { y, max: 1000, following: false, frozen: false, ...more }), from);
const hidden = () => scroll(shownAt(100), [200]);

describe('afterScroll', () => {
  it('hides after 24 px down, counted over several scrolls', () => {
    expect(scroll(shownAt(100), [110, 123]).hidden).toBe(false);
    expect(scroll(shownAt(100), [110, 124]).hidden).toBe(true);
  });

  it('shows after 24 px up, anywhere in the page', () => {
    expect(scroll(hidden(), [190, 177]).hidden).toBe(true);
    expect(scroll(hidden(), [190, 176]).hidden).toBe(false);
  });

  it('starts counting again when the direction changes, so a trembling finger changes nothing', () => {
    expect(scroll(shownAt(100), [120, 100, 120, 100, 120]).hidden).toBe(false);
    expect(scroll(hidden(), [180, 200, 180, 200, 180]).hidden).toBe(true);
    expect(scroll(shownAt(100), [100, 100]).hidden).toBe(false);
  });

  it('always shows at the top, and on a page too short to scroll', () => {
    expect(scroll(hidden(), [0]).hidden).toBe(false);
    expect(scroll(hidden(), [0], { following: true }).hidden).toBe(false);
    expect(scroll(shownAt(0), [50], { max: 0 }).hidden).toBe(false);
    expect(scroll(hidden(), [200], { max: -20 }).hidden).toBe(false);
  });

  it('does not count the bounce at the ends', () => {
    expect(scroll(shownAt(1000), [1040, 1000]).hidden).toBe(false);
    const down = scroll(shownAt(900), [1000]);
    expect(scroll(down, [1060, 1000]).hidden).toBe(true);
    expect(scroll(shownAt(0), [-40, 0]).hidden).toBe(false);
  });

  it('may hide but never shows while the page follows the audio', () => {
    expect(scroll(shownAt(100), [200], { following: true }).hidden).toBe(true);
    expect(scroll(hidden(), [100, 50], { following: true }).hidden).toBe(true);
    // Also a long way up, as "Jump to current" may go.
    expect(scroll(hidden(), [2], { following: true }).hidden).toBe(true);
  });

  it('stays as it is while something is open over the page', () => {
    expect(scroll(shownAt(100), [200], { frozen: true }).hidden).toBe(false);
    expect(scroll(hidden(), [50], { frozen: true }).hidden).toBe(true);
    // Also while frozen: nothing would look again when the dialog closes.
    expect(scroll(hidden(), [0], { frozen: true }).hidden).toBe(false);
    // Counting starts where the page was left.
    expect(scroll(scroll(hidden(), [50], { frozen: true }), [40]).hidden).toBe(true);
  });
});

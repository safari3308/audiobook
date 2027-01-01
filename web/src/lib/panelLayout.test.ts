import { describe, expect, it } from 'vitest';
import { clampPanelHeight, DEFAULT_PANEL_HEIGHT, defaultPanel, maxPanelHeight, MIN_PANEL_HEIGHT, parsePanel } from './panelLayout';

describe('panelLayout', () => {
  it('limits the height to 120 px and 60 % of the column', () => {
    expect(clampPanelHeight(50, 1000)).toBe(MIN_PANEL_HEIGHT);
    expect(clampPanelHeight(900, 1000)).toBe(600);
    expect(clampPanelHeight(300, 1000)).toBe(300);
    expect(clampPanelHeight(300.4, 1000)).toBe(300);
  });
  it('never goes below the minimum, even in a very short column', () => {
    expect(maxPanelHeight(100)).toBe(MIN_PANEL_HEIGHT);
    expect(clampPanelHeight(500, 100)).toBe(MIN_PANEL_HEIGHT);
  });
  it('has no upper bound while the column is unmeasured, and repairs a bad height', () => {
    expect(maxPanelHeight(0)).toBe(Infinity);
    expect(clampPanelHeight(900, 0)).toBe(900);
    expect(clampPanelHeight(Number.NaN, 1000)).toBe(DEFAULT_PANEL_HEIGHT);
    expect(clampPanelHeight(null, 1000)).toBe(DEFAULT_PANEL_HEIGHT);
  });
  it('parses stored values field by field', () => {
    expect(parsePanel(undefined)).toEqual(defaultPanel());
    expect(parsePanel({ height: 300, open: true, tab: 'narration' }).height).toBe(300); // a stored height is kept
    expect(parsePanel({ height: 260, open: true, tab: 'narration' }).height).toBeNull(); // the old default was never a choice
    expect(parsePanel({ open: true }).height).toBeNull();
    expect(defaultPanel().height).toBeNull();
    expect(DEFAULT_PANEL_HEIGHT).toBe(320);
    expect(parsePanel({ height: 400, open: false, tab: 'problems' })).toEqual({ height: 400, open: false, tab: 'problems' });
    expect(parsePanel({ height: 400, open: true, tab: 'spellcheck' })).toEqual({ height: 400, open: true, tab: 'spellcheck' });
    expect(parsePanel({ height: Infinity, open: 1, tab: 'terminal' })).toEqual(defaultPanel());
  });
});

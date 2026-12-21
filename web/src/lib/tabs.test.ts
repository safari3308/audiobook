import { describe, expect, it } from 'vitest';
import {
  MAX_TABS, activate, deactivate, closeAll, closeOthers, closeTab, emptyTabs, neighbourKey, openTab, pinChapterTab, pruneTabs, setPinned, tabKey, tabPath,
  type TabsState,
} from './tabs';

const keys = (s: TabsState) => s.tabs.map((t) => t.key);
const open = (s: TabsState, chapterId: string, pin = false, kind: 'chapter' | 'preview' = 'chapter') => openTab(s, { kind, chapterId, pin }).state;

describe('openTab', () => {
  it('opens an unpinned tab and makes it active', () => {
    const s = open(emptyTabs, 'a');
    expect(keys(s)).toEqual(['chapter:a']);
    expect(s.activeKey).toBe('chapter:a');
    expect(s.tabs[0].pinned).toBe(false);
  });

  it('replaces the unpinned tab of the same kind in place', () => {
    let s = open(emptyTabs, 'a', true);
    s = open(s, 'b');
    s = open(s, 'c');
    expect(keys(s)).toEqual(['chapter:a', 'chapter:c']);
    expect(s.activeKey).toBe('chapter:c');
  });

  it('keeps one unpinned tab per kind', () => {
    let s = open(emptyTabs, 'a');
    s = open(s, 'a', false, 'preview');
    s = open(s, 'b', false, 'preview');
    expect(keys(s)).toEqual(['chapter:a', 'preview:b']);
  });

  it('activates and pins an existing tab without duplicating it', () => {
    let s = open(emptyTabs, 'a');
    s = open(s, 'b', true);
    s = open(s, 'a', true);
    expect(keys(s)).toEqual(['chapter:a', 'chapter:b']);
    expect(s.tabs.every((t) => t.pinned)).toBe(true);
    expect(s.activeKey).toBe('chapter:a');
  });

  it('returns the same state when the tab is already active and unchanged', () => {
    const s = open(emptyTabs, 'a');
    expect(openTab(s, { kind: 'chapter', chapterId: 'a' }).state).toBe(s);
  });

  it('never unpins a pinned tab on a plain open', () => {
    const s = open(open(emptyTabs, 'a', true), 'a');
    expect(s.tabs[0].pinned).toBe(true);
  });

  it('30 single clicks leave one tab', () => {
    let s = emptyTabs;
    for (let i = 0; i < 30; i++) s = open(s, `c${i}`);
    expect(s.tabs).toHaveLength(1);
    expect(s.activeKey).toBe('chapter:c29');
  });

  it('30 double clicks leave 12 pinned tabs and refuse the rest', () => {
    let s = emptyTabs;
    let refused = 0;
    for (let i = 0; i < 30; i++) {
      for (const pin of [false, true]) {
        const r = openTab(s, { kind: 'chapter', chapterId: `c${i}`, pin });
        if (r.refused) refused++;
        s = r.state;
      }
    }
    expect(s.tabs).toHaveLength(MAX_TABS);
    expect(s.tabs.every((t) => t.pinned)).toBe(true);
    expect(refused).toBeGreaterThan(0);
  });

  it('closes the oldest unpinned tab when full', () => {
    let s = emptyTabs;
    for (let i = 0; i < 11; i++) s = open(s, `p${i}`, true);
    s = open(s, 'x', false, 'preview'); // the 12th, unpinned, other kind
    s = openTab(s, { kind: 'chapter', chapterId: 'y' }).state; // new unpinned chapter tab: no transient chapter tab exists
    expect(s.tabs).toHaveLength(MAX_TABS);
    expect(keys(s)).not.toContain('preview:x');
    expect(s.activeKey).toBe('chapter:y');
  });
});

describe('closeTab', () => {
  const three = () => open(open(open(emptyTabs, 'a', true), 'b', true), 'c', true);

  it('activates the right neighbour, else the left, else none', () => {
    let s = activate(three(), 'chapter:b');
    s = closeTab(s, 'chapter:b');
    expect(s.activeKey).toBe('chapter:c');
    s = closeTab(s, 'chapter:c');
    expect(s.activeKey).toBe('chapter:a');
    s = closeTab(s, 'chapter:a');
    expect(s).toEqual(emptyTabs);
  });

  it('keeps the active tab when another closes, and ignores unknown keys', () => {
    const s = three();
    expect(closeTab(s, 'chapter:a').activeKey).toBe('chapter:c');
    expect(closeTab(s, 'nope')).toBe(s);
  });
});

describe('closeOthers, closeAll, pin', () => {
  const s = open(open(emptyTabs, 'a', true), 'b', true);
  it('closeOthers keeps one active tab', () => {
    expect(closeOthers(s, 'chapter:a')).toEqual({ tabs: [s.tabs[0]], activeKey: 'chapter:a' });
    expect(closeOthers(s, 'nope')).toBe(s);
  });
  it('closeAll empties', () => expect(closeAll()).toEqual(emptyTabs));
  it('setPinned toggles and is a no-op when unchanged', () => {
    const u = setPinned(s, 'chapter:a', false);
    expect(u.tabs[0].pinned).toBe(false);
    expect(setPinned(u, 'chapter:a', false)).toBe(u);
    expect(setPinned(u, 'nope', true)).toBe(u);
  });
  it('pinChapterTab pins the chapter editor tab only', () => {
    let t = open(open(emptyTabs, 'a'), 'a', false, 'preview');
    t = pinChapterTab(t, 'a');
    expect(t.tabs.map((x) => x.pinned)).toEqual([true, false]);
  });
});

describe('deactivate', () => {
  it('clears the active key and is a no-op when none is active', () => {
    const s = open(emptyTabs, 'a', true);
    expect(deactivate(s)).toEqual({ tabs: s.tabs, activeKey: null });
    const n = deactivate(s);
    expect(deactivate(n)).toBe(n);
  });
});

describe('activate and neighbourKey', () => {
  const s = activate(open(open(emptyTabs, 'a', true), 'b', true), 'chapter:a');
  it('activate ignores unknown keys', () => {
    expect(activate(s, 'nope')).toBe(s);
    expect(activate(s, 'chapter:a')).toBe(s);
  });
  it('wraps around both ways', () => {
    expect(neighbourKey(s, 1)).toBe('chapter:b');
    expect(neighbourKey(s, -1)).toBe('chapter:b');
    expect(neighbourKey(emptyTabs, 1)).toBeNull();
  });
  it('starts at an end when no tab is active', () => {
    const n = { ...s, activeKey: null };
    expect(neighbourKey(n, 1)).toBe('chapter:a');
    expect(neighbourKey(n, -1)).toBe('chapter:b');
  });
});

describe('pruneTabs', () => {
  const s = activate(['a', 'b', 'c', 'd'].reduce((acc, id) => open(acc, id, true), emptyTabs), 'chapter:b');
  it('returns the same state when everything exists', () => expect(pruneTabs(s, () => true)).toBe(s));
  it('keeps the active tab when another goes', () => {
    const p = pruneTabs(s, (id) => id !== 'c');
    expect(keys(p)).toEqual(['chapter:a', 'chapter:b', 'chapter:d']);
    expect(p.activeKey).toBe('chapter:b');
  });
  it('moves to the right neighbour, else the left, when the active tab goes', () => {
    expect(pruneTabs(s, (id) => id !== 'b').activeKey).toBe('chapter:c');
    expect(pruneTabs(activate(s, 'chapter:d'), (id) => id !== 'd').activeKey).toBe('chapter:c');
    expect(pruneTabs(s, () => false)).toEqual(emptyTabs);
  });
  it('handles a state with no active tab', () => {
    expect(pruneTabs({ ...s, activeKey: null }, (id) => id === 'a').activeKey).toBeNull();
  });
});

describe('tabKey and tabPath', () => {
  it('builds keys and routes', () => {
    expect(tabKey('preview', 'x')).toBe('preview:x');
    expect(tabPath('b1', { kind: 'chapter', chapterId: 'x' })).toBe('/books/b1/chapters/x');
    expect(tabPath('b1', { kind: 'preview', chapterId: 'x' })).toBe('/books/b1/preview/x');
  });
});

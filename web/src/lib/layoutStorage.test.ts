import { describe, expect, it } from 'vitest';
import { browserStorage, defaultLayout, loadLayout, saveLayout } from './layoutStorage';

function memory(initial: Record<string, string> = {}): Storage {
  const m = new Map(Object.entries(initial));
  return {
    get length() { return m.size; },
    clear: () => m.clear(),
    getItem: (k) => m.get(k) ?? null,
    key: (i) => [...m.keys()][i] ?? null,
    removeItem: (k) => void m.delete(k),
    setItem: (k, v) => void m.set(k, v),
  };
}
const K = 'audiobook.studio.layout.b1';

describe('layoutStorage', () => {
  it('round-trips tabs, the active tab and the Inspector tab per Book', () => {
    const s = memory();
    const tabs = { tabs: [{ key: 'chapter:a', kind: 'chapter' as const, chapterId: 'a', pinned: true }, { key: 'preview:a', kind: 'preview' as const, chapterId: 'a', pinned: false }], activeKey: 'preview:a' };
    saveLayout(s, 'b1', { tabs, inspector: 'publish' });
    expect(loadLayout(s, 'b1')).toEqual({ tabs, inspector: 'publish' });
    expect(loadLayout(s, 'other')).toEqual(defaultLayout());
  });

  it('a partial save keeps the other part', () => {
    const s = memory();
    saveLayout(s, 'b1', { inspector: 'export' });
    saveLayout(s, 'b1', { tabs: { tabs: [{ key: 'chapter:a', kind: 'chapter', chapterId: 'a', pinned: false }], activeKey: 'chapter:a' } });
    const l = loadLayout(s, 'b1');
    expect(l.inspector).toBe('export');
    expect(l.tabs.tabs).toHaveLength(1);
  });

  it('returns defaults for missing, corrupt or wrongly shaped data', () => {
    expect(loadLayout(memory(), 'b1')).toEqual(defaultLayout());
    for (const raw of ['{nope', 'null', '5', '"x"']) expect(loadLayout(memory({ [K]: raw }), 'b1')).toEqual(defaultLayout());
    expect(loadLayout(memory({ [K]: '{"tabs":"x","inspector":"bad"}' }), 'b1')).toEqual(defaultLayout());
    expect(loadLayout(null, 'b1')).toEqual(defaultLayout());
  });

  it('drops invalid, duplicate and surplus tabs and an active key that is not open', () => {
    const tabs = [
      { kind: 'chapter', chapterId: 'a', pinned: true },
      { kind: 'chapter', chapterId: 'a', pinned: false },
      { kind: 'video', chapterId: 'b' },
      { kind: 'chapter', chapterId: '' },
      { kind: 'chapter' },
      null,
      ...Array.from({ length: 20 }, (_, i) => ({ kind: 'preview', chapterId: `p${i}` })),
    ];
    const l = loadLayout(memory({ [K]: JSON.stringify({ tabs, activeKey: 'chapter:zzz' }) }), 'b1');
    expect(l.tabs.tabs).toHaveLength(12);
    expect(l.tabs.tabs[0]).toEqual({ key: 'chapter:a', kind: 'chapter', chapterId: 'a', pinned: true });
    expect(l.tabs.tabs[1].pinned).toBe(false);
    expect(l.tabs.activeKey).toBeNull();
  });

  it('ignores storage that throws', () => {
    const bad = { getItem: () => { throw new Error('denied'); }, setItem: () => { throw new Error('quota'); } } as unknown as Storage;
    expect(loadLayout(bad, 'b1')).toEqual(defaultLayout());
    expect(() => saveLayout(bad, 'b1', { inspector: 'export' })).not.toThrow();
    expect(() => saveLayout(null, 'b1', { inspector: 'export' })).not.toThrow();
  });

  it('browserStorage returns localStorage, or null when access throws', () => {
    expect(browserStorage()).not.toBeNull();
    const orig = Object.getOwnPropertyDescriptor(window, 'localStorage')!;
    Object.defineProperty(window, 'localStorage', { configurable: true, get: () => { throw new Error('denied'); } });
    expect(browserStorage()).toBeNull();
    Object.defineProperty(window, 'localStorage', orig);
  });
});

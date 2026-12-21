import { defaultPanel, parsePanel, type PanelLayout } from './panelLayout';
import { MAX_TABS, tabKey, type EditorTab, type TabKind, type TabsState } from './tabs';

export type InspectorTab = 'metadata' | 'publish' | 'export';
export const inspectorTabs: readonly InspectorTab[] = ['metadata', 'publish', 'export'];

/** What the Book workspace remembers per Book. */
export interface BookLayout {
  tabs: TabsState;
  inspector: InspectorTab;
  panel: PanelLayout;
}

export const defaultLayout = (): BookLayout => ({ tabs: { tabs: [], activeKey: null }, inspector: 'metadata', panel: defaultPanel() });

const storageKey = (bookId: string) => `audiobook.studio.layout.${bookId}`;
const isKind = (v: unknown): v is TabKind => v === 'chapter' || v === 'preview';

/** localStorage, or null when the browser refuses access (privacy mode, disabled storage). */
export function browserStorage(): Storage | null {
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

/** Reads and validates the layout of a Book; anything missing, unreadable or malformed gives the defaults. */
export function loadLayout(storage: Storage | null, bookId: string): BookLayout {
  const fallback = defaultLayout();
  if (!storage) return fallback;
  try {
    const raw = storage.getItem(storageKey(bookId));
    if (!raw) return fallback;
    const data: unknown = JSON.parse(raw);
    if (typeof data !== 'object' || data === null) return fallback;
    const o = data as Record<string, unknown>;
    const seen = new Set<string>();
    const tabs: EditorTab[] = [];
    for (const item of Array.isArray(o.tabs) ? o.tabs : []) {
      if (typeof item !== 'object' || item === null) continue;
      const t = item as Record<string, unknown>;
      if (!isKind(t.kind) || typeof t.chapterId !== 'string' || t.chapterId === '') continue;
      const key = tabKey(t.kind, t.chapterId);
      if (seen.has(key) || tabs.length >= MAX_TABS) continue;
      seen.add(key);
      tabs.push({ key, kind: t.kind, chapterId: t.chapterId, pinned: t.pinned === true });
    }
    const activeKey = typeof o.activeKey === 'string' && seen.has(o.activeKey) ? o.activeKey : null;
    const inspector = inspectorTabs.find((x) => x === o.inspector) ?? 'metadata';
    return { tabs: { tabs, activeKey }, inspector, panel: parsePanel(o.panel) };
  } catch {
    return fallback;
  }
}

/** Writes the given parts of a Book's layout, keeping the rest (it re-reads storage first, so each hook owns only its part). Failures (quota, disabled storage) are ignored. */
export function saveLayout(storage: Storage | null, bookId: string, patch: Partial<BookLayout>): void {
  if (!storage) return;
  try {
    const next = { ...loadLayout(storage, bookId), ...patch };
    storage.setItem(
      storageKey(bookId),
      JSON.stringify({
        tabs: next.tabs.tabs.map((t) => ({ kind: t.kind, chapterId: t.chapterId, pinned: t.pinned })),
        activeKey: next.tabs.activeKey,
        inspector: next.inspector,
        panel: next.panel,
      })
    );
  } catch {
    // Remembering the layout is a convenience; never break the workspace over it.
  }
}

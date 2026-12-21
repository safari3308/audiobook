/** Editor tabs of the Book workspace: a pure model and its reducers (no React, no storage). */

export type TabKind = 'chapter' | 'preview';

export interface EditorTab {
  /** `<kind>:<chapterId>`; unique within a Book. */
  key: string;
  kind: TabKind;
  chapterId: string;
  /** An unpinned tab is transient: the next unpinned open of the same kind replaces it. */
  pinned: boolean;
}

export interface TabsState {
  tabs: EditorTab[];
  activeKey: string | null;
}

export const MAX_TABS = 12;
export const emptyTabs: TabsState = { tabs: [], activeKey: null };

export const tabKey = (kind: TabKind, chapterId: string) => `${kind}:${chapterId}`;

export interface OpenRequest {
  kind: TabKind;
  chapterId: string;
  /** Open (or turn) the tab into a pinned one. */
  pin?: boolean;
}

export interface OpenResult {
  state: TabsState;
  /** True when the tab limit is reached and every tab is pinned: nothing was opened. */
  refused: boolean;
}

/**
 * Opens a tab and makes it active. An existing tab is only activated (and pinned when asked). A new unpinned
 * tab replaces the existing unpinned tab of the same kind, in place. Beyond MAX_TABS the oldest unpinned tab
 * closes; when all are pinned the request is refused.
 */
export function openTab(state: TabsState, req: OpenRequest): OpenResult {
  const key = tabKey(req.kind, req.chapterId);
  const at = state.tabs.findIndex((t) => t.key === key);
  if (at >= 0) {
    const existing = state.tabs[at];
    const pinned = existing.pinned || Boolean(req.pin);
    if (state.activeKey === key && pinned === existing.pinned) return { state, refused: false };
    const tabs = pinned === existing.pinned ? state.tabs : state.tabs.map((t, i) => (i === at ? { ...t, pinned } : t));
    return { state: { tabs, activeKey: key }, refused: false };
  }
  const tab: EditorTab = { key, kind: req.kind, chapterId: req.chapterId, pinned: Boolean(req.pin) };
  if (!tab.pinned) {
    const transient = state.tabs.findIndex((t) => !t.pinned && t.kind === req.kind);
    if (transient >= 0) {
      const tabs = state.tabs.map((t, i) => (i === transient ? tab : t));
      return { state: { tabs, activeKey: key }, refused: false };
    }
  }
  let tabs = state.tabs;
  if (tabs.length >= MAX_TABS) {
    const oldest = tabs.findIndex((t) => !t.pinned);
    if (oldest < 0) return { state, refused: true };
    tabs = tabs.filter((_, i) => i !== oldest);
  }
  return { state: { tabs: [...tabs, tab], activeKey: key }, refused: false };
}

/** Closes a tab. Closing the active tab activates its right neighbour, else the left one, else nothing. */
export function closeTab(state: TabsState, key: string): TabsState {
  const at = state.tabs.findIndex((t) => t.key === key);
  if (at < 0) return state;
  const tabs = state.tabs.filter((t) => t.key !== key);
  if (state.activeKey !== key) return { tabs, activeKey: state.activeKey };
  const next = tabs[at] ?? tabs[at - 1];
  return { tabs, activeKey: next?.key ?? null };
}

/** Keeps only `key` (which becomes active). */
export function closeOthers(state: TabsState, key: string): TabsState {
  const keep = state.tabs.find((t) => t.key === key);
  return keep ? { tabs: [keep], activeKey: key } : state;
}

export const closeAll = (): TabsState => emptyTabs;

export function setPinned(state: TabsState, key: string, pinned: boolean): TabsState {
  const at = state.tabs.findIndex((t) => t.key === key);
  if (at < 0 || state.tabs[at].pinned === pinned) return state;
  return { ...state, tabs: state.tabs.map((t, i) => (i === at ? { ...t, pinned } : t)) };
}

/** Pins every tab of a Chapter's editor (the first edit makes the tab permanent). */
export function pinChapterTab(state: TabsState, chapterId: string): TabsState {
  return setPinned(state, tabKey('chapter', chapterId), true);
}

/** No tab is active (the URL names no Chapter). */
export function deactivate(state: TabsState): TabsState {
  return state.activeKey === null ? state : { ...state, activeKey: null };
}

export function activate(state: TabsState, key: string): TabsState {
  if (state.activeKey === key || !state.tabs.some((t) => t.key === key)) return state;
  return { ...state, activeKey: key };
}

/** The tab `delta` places from the active one, wrapping around. */
export function neighbourKey(state: TabsState, delta: 1 | -1): string | null {
  const n = state.tabs.length;
  if (n === 0) return null;
  const at = state.tabs.findIndex((t) => t.key === state.activeKey);
  if (at < 0) return state.tabs[delta === 1 ? 0 : n - 1].key;
  return state.tabs[(at + delta + n) % n].key;
}

/** Drops tabs whose Chapter no longer exists. Returns the same object when nothing changed. */
export function pruneTabs(state: TabsState, exists: (chapterId: string) => boolean): TabsState {
  const tabs = state.tabs.filter((t) => exists(t.chapterId));
  if (tabs.length === state.tabs.length) return state;
  if (state.activeKey && tabs.some((t) => t.key === state.activeKey)) return { tabs, activeKey: state.activeKey };
  // The active tab went: take the one that now sits where it was.
  const was = state.tabs.findIndex((t) => t.key === state.activeKey);
  const next = was < 0 ? undefined : (state.tabs.slice(was + 1).find((t) => tabs.includes(t)) ?? [...state.tabs.slice(0, was)].reverse().find((t) => tabs.includes(t)));
  return { tabs, activeKey: next?.key ?? null };
}

export function tabPath(bookId: string, tab: Pick<EditorTab, 'kind' | 'chapterId'>): string {
  return `/books/${bookId}/${tab.kind === 'preview' ? 'preview' : 'chapters'}/${tab.chapterId}`;
}

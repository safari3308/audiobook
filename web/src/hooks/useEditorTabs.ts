import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useLocation, useNavigate, useParams } from 'react-router-dom';
import type { ChapterStat } from '../api/books';
import { browserStorage, loadLayout, saveLayout } from '../lib/layoutStorage';
import {
  activate, closeAll, deactivate, closeOthers, closeTab, neighbourKey, openTab, pinChapterTab, pruneTabs, setPinned, tabKey, tabPath,
  type TabKind, type TabsState,
} from '../lib/tabs';

/** Why an open request was turned down; the caller shows a notice for it. */
export type TabNotice = 'full' | '';

/**
 * The open editor tabs of one Book. The URL names the active tab (`/chapters/:cid` or `/preview/:cid`), the tab
 * set lives here, is remembered in localStorage and is pruned when a Chapter disappears. Create it before any
 * early return and key the component by Book id so a different Book starts from its own layout. `hidden` is true while
 * something else covers the tabs: their shortcuts then do nothing.
 */
export function useEditorTabs(bookId: string, chapters: ChapterStat[] | null, hidden = false, guard: (leave: () => void) => void = (leave) => leave()) {
  const navigate = useNavigate();
  const { pathname, state: locationState } = useLocation();
  const { cid } = useParams();
  const routeKind: TabKind = pathname.includes('/preview/') ? 'preview' : 'chapter';
  const routeKey = cid ? tabKey(routeKind, cid) : null;
  const [state, setState] = useState<TabsState>(() => loadLayout(browserStorage(), bookId).tabs);
  const [notice, setNotice] = useState<TabNotice>('');
  const ref = useRef(state);
  const guardRef = useRef(guard);
  useEffect(() => {
    guardRef.current = guard;
  });
  const navigateRef = useRef(navigate);
  const locationStateRef = useRef<unknown>(locationState);
  useEffect(() => {
    navigateRef.current = navigate;
    locationStateRef.current = locationState;
  });
  // chapters is stable between loads (useAsync keeps `data` until the next load), unlike the useAsync object.
  const ids = useMemo(() => (chapters ? new Set(chapters.map((c) => c.id)) : null), [chapters]);

  const commit = useCallback((next: TabsState) => {
    ref.current = next;
    setState(next);
  }, []);
  const go = useCallback(
    (key: string | null, replace = false) => {
      const tab = key ? ref.current.tabs.find((t) => t.key === key) : undefined;
      navigateRef.current(tab ? tabPath(bookId, tab) : `/books/${bookId}`, { replace, state: replace ? locationStateRef.current : undefined }); // a replaced page keeps a review open over it
    },
    [bookId]
  );

  // Chapters that no longer exist close their tabs.
  useEffect(() => {
    if (!ids) return;
    const before = ref.current;
    const next = pruneTabs(before, (id) => ids.has(id));
    if (next === before) return;
    commit(next);
    if (routeKey && before.tabs.some((t) => t.key === routeKey) && !next.tabs.some((t) => t.key === routeKey)) go(next.activeKey, true);
  }, [ids, routeKey, commit, go]);

  // The URL is the active tab: a link, a reload or a Next-chapter link opens its tab.
  useEffect(() => {
    if (!ids) return;
    if (!cid || !routeKey) {
      // Nothing open in the URL: the tabs stay, none is active. We never redirect to the remembered tab: the
      // author may just have come back from the Books list.
      const next = deactivate(ref.current);
      if (next !== ref.current) commit(next);
      return;
    }
    if (!ids.has(cid)) return; // not loaded yet (a Chapter just split off) or gone; the Chapter page says which
    const result = openTab(ref.current, { kind: routeKind, chapterId: cid });
    if (result.refused) {
      setNotice('full');
      go(ref.current.activeKey, true);
      return;
    }
    if (result.state !== ref.current) commit(result.state);
  }, [ids, cid, routeKey, routeKind, commit, go]);

  useEffect(() => {
    saveLayout(browserStorage(), bookId, { tabs: state });
  }, [bookId, state]);

  const open = useCallback(
    (kind: TabKind, chapterId: string, pin = false) => {
      const result = openTab(ref.current, { kind, chapterId, pin });
      if (result.refused) {
        setNotice('full');
        return false;
      }
      setNotice('');
      commit(result.state);
      go(result.state.activeKey);
      return true;
    },
    [commit, go]
  );
  const select = useCallback(
    (key: string) => {
      commit(activate(ref.current, key));
      go(key);
    },
    [commit, go]
  );
  const close = useCallback(
    (key: string) => {
      const wasActive = ref.current.activeKey === key;
      const next = closeTab(ref.current, key);
      commit(next);
      if (wasActive) go(next.activeKey);
    },
    [commit, go]
  );
  const keepOnly = useCallback(
    (key: string) => {
      commit(closeOthers(ref.current, key));
      go(key);
    },
    [commit, go]
  );
  const closeEverything = useCallback(() => {
    commit(closeAll());
    go(null);
  }, [commit, go]);
  const pin = useCallback(
    (key: string, pinned: boolean) => commit(setPinned(ref.current, key, pinned)),
    [commit]
  );
  const pinChapter = useCallback((chapterId: string) => commit(pinChapterTab(ref.current, chapterId)), [commit]);
  const step = useCallback(
    (delta: 1 | -1) => {
      const key = neighbourKey(ref.current, delta);
      if (key) select(key);
    },
    [select]
  );
  const closeActive = useCallback(() => {
    if (ref.current.activeKey) close(ref.current.activeKey);
  }, [close]);

  // Alt+Left / Alt+Right switch tabs and Alt+W closes the active one. Cmd/Ctrl+W and Cmd/Ctrl+Tab stay the browser's.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!e.altKey || e.ctrlKey || e.metaKey || e.shiftKey || e.isComposing) return;
      // Option+Arrow moves by word on macOS and Option+W types a character there: leave text fields alone.
      const target = e.target as HTMLElement | null;
      if (target?.closest?.('input, textarea, select, [contenteditable]:not([contenteditable="false"]), [role="textbox"]')) return;
      if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
        e.preventDefault();
        if (!hidden) guardRef.current(() => step(e.key === 'ArrowRight' ? 1 : -1));
      } else if (e.code === 'KeyW') {
        e.preventDefault();
        if (!hidden) guardRef.current(closeActive);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [step, closeActive, hidden]);

  return {
    tabs: state.tabs,
    activeKey: state.activeKey,
    notice,
    dismissNotice: useCallback(() => setNotice(''), []),
    open,
    select,
    close,
    keepOnly,
    closeEverything,
    pin,
    pinChapter,
  };
}

export type EditorTabs = ReturnType<typeof useEditorTabs>;

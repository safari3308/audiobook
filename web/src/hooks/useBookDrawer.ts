import { useCallback, useEffect, useRef, useState, type RefObject } from 'react';
import { useEscape } from './useEscape';

export type DrawerTab = 'details' | 'publish' | 'export';

/**
 * The drawer with Book details, Publish and Export. It is closed when a Book opens. Closing it with unsaved
 * details asks first (`asking`), and so does leaving the Book by a link that goes through `guard`. Focus returns to what opened it, or to `fallback` when that is gone.
 */
export function useBookDrawer(fallback: RefObject<HTMLElement | null>) {
  const [tab, setTab] = useState<DrawerTab | null>(null);
  const [asking, setAsking] = useState(false);
  /** Changes on every request to open a tab, so the drawer takes focus even when it is already open. */
  const [opened, setOpened] = useState(0);
  const [dirty, setDirty] = useState(false);
  /** What to do after the author agreed to lose the details. */
  const next = useRef<(() => void) | null>(null);
  const opener = useRef<HTMLElement | null>(null);

  const open = useCallback((next: DrawerTab) => {
    const active = document.activeElement as HTMLElement | null;
    opener.current = active && active !== document.body ? active : null;
    setTab(next);
    setOpened((n) => n + 1);
  }, []);
  const close = useCallback(() => {
    const go = next.current;
    next.current = null;
    setAsking(false);
    setDirty(false);
    setTab(null);
    (opener.current?.isConnected ? opener.current : fallback.current)?.focus();
    go?.();
  }, [fallback]);
  const requestClose = useCallback(() => {
    if (dirty) setAsking(true);
    else close();
  }, [dirty, close]);
  const keepOpen = useCallback(() => {
    next.current = null;
    setAsking(false);
  }, []);
  /** Asks before `then` when there are unsaved details. Returns false when there are none and nothing was asked. */
  const guard = useCallback(
    (then: () => void) => {
      if (!dirty) return false;
      next.current = then;
      setAsking(true);
      return true;
    },
    [dirty]
  );
  // Closing the tab or reloading: the browser asks in its own words.
  useEffect(() => {
    if (!dirty) return;
    const ask = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener('beforeunload', ask);
    return () => window.removeEventListener('beforeunload', ask);
  }, [dirty]);
  useEscape(tab !== null, requestClose, '[data-drawer]');

  return { tab, opened, asking, dirty, open, setTab, setDirty, close, requestClose, keepOpen, guard };
}

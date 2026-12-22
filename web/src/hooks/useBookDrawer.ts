import { useCallback, useRef, useState, type RefObject } from 'react';
import { useEscape } from './useEscape';

export type DrawerTab = 'details' | 'publish' | 'export';

/**
 * The drawer with Book details, Publish and Export. It is closed when a Book opens. Closing it with unsaved
 * details asks first (`asking`). Focus returns to what opened it, or to `fallback` when that is gone.
 */
export function useBookDrawer(fallback: RefObject<HTMLElement | null>) {
  const [tab, setTab] = useState<DrawerTab | null>(null);
  const [asking, setAsking] = useState(false);
  /** Changes on every request to open a tab, so the drawer takes focus even when it is already open. */
  const [opened, setOpened] = useState(0);
  const [dirty, setDirty] = useState(false);
  const opener = useRef<HTMLElement | null>(null);

  const open = useCallback((next: DrawerTab) => {
    const active = document.activeElement as HTMLElement | null;
    opener.current = active && active !== document.body ? active : null;
    setTab(next);
    setOpened((n) => n + 1);
  }, []);
  const close = useCallback(() => {
    setAsking(false);
    setDirty(false);
    setTab(null);
    (opener.current?.isConnected ? opener.current : fallback.current)?.focus();
  }, [fallback]);
  const requestClose = useCallback(() => {
    if (dirty) setAsking(true);
    else close();
  }, [dirty, close]);
  const keepOpen = useCallback(() => setAsking(false), []);
  useEscape(tab !== null, requestClose, '[data-drawer]');

  return { tab, opened, asking, dirty, open, setTab, setDirty, close, requestClose, keepOpen };
}

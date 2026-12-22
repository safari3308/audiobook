import { useCallback, useEffect, useRef, useState } from 'react';
import { browserStorage, loadLayout, saveLayout } from '../lib/layoutStorage';
import { clampPanelHeight, maxPanelHeight, type PanelLayout, type PanelTab } from '../lib/panelLayout';
import { hasShortcutModifier } from '../lib/platform';

/**
 * The bottom panel's state: height, open or closed and the active tab are remembered per Book through the
 * layout storage (only the `panel` part is written); maximized is transient. The shown height is the stored one
 * clamped to the column, so shrinking the window never rewrites the author's choice.
 * Key the calling component by Book id.
 */
export function usePanelLayout(bookId: string, columnHeight: number) {
  const [layout, setLayout] = useState<PanelLayout>(() => loadLayout(browserStorage(), bookId).panel);
  const [maximized, setMaximized] = useState(false);

  useEffect(() => {
    saveLayout(browserStorage(), bookId, { panel: layout });
  }, [bookId, layout]);

  const setHeight = useCallback((height: number) => setLayout((l) => ({ ...l, height: clampPanelHeight(height, columnHeight) })), [columnHeight]);
  const setOpen = useCallback((open: boolean) => {
    setLayout((l) => (l.open === open ? l : { ...l, open }));
    if (!open) setMaximized(false);
  }, []);
  const toggle = useCallback(() => setOpen(!layout.open), [setOpen, layout.open]);
  const setTab = useCallback((tab: PanelTab) => setLayout((l) => (l.tab === tab ? l : { ...l, tab })), []);
  /** Opens the panel on a tab (the status bar and the Problems badge do this). */
  const show = useCallback((tab: PanelTab) => setLayout((l) => ({ ...l, open: true, tab })), []);
  const toggleMaximized = useCallback(() => setMaximized((m) => !m), []);

  /** Leaves the maximized state, so the Chapter list and the Chapter are visible again. */
  const restore = useCallback(() => setMaximized(false), []);

  return {
    open: layout.open,
    tab: layout.tab,
    maximized: layout.open && maximized,
    /** Height to draw, within 120 px and 60 % of the column. */
    height: clampPanelHeight(layout.height, columnHeight),
    maxHeight: maxPanelHeight(columnHeight),
    setHeight,
    setOpen,
    toggle,
    setTab,
    show,
    toggleMaximized,
    restore,
  };
}

export type PanelState = ReturnType<typeof usePanelLayout>;

/** The J key by what it types, so Dvorak or AZERTY users get their own J; layouts without a Latin J fall back to the physical key. */
function isJ(e: Pick<KeyboardEvent, 'key' | 'code'>): boolean {
  if (/^[a-z]$/i.test(e.key)) return e.key.toLowerCase() === 'j';
  return e.code === 'KeyJ';
}

/**
 * Cmd/Ctrl+J runs `onToggle`. It is not a text-editing key, so it works from inputs too; it stays quiet while
 * a modal dialog is open (the page behind it is inert) and during IME composition. The listener is removed on unmount.
 */
export function usePanelShortcut(onToggle: () => void, mac?: boolean) {
  const ref = useRef(onToggle);
  useEffect(() => {
    ref.current = onToggle;
  });
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.isComposing || e.repeat || !isJ(e) || !hasShortcutModifier(e, mac)) return;
      // A modal dialog or an open tab menu owns the keyboard.
      if (document.querySelector('[aria-modal="true"], [role="menu"]')) return;
      e.preventDefault();
      ref.current();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [mac]);
}

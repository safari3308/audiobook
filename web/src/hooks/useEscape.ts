import { useEffect, useRef } from 'react';

const TEXT_FIELD = 'input:not([type="checkbox"]):not([type="range"]), textarea, select, [contenteditable]:not([contenteditable="false"])';

/**
 * Runs `onEscape` for an Escape nothing nearer has used, while `active`. A text field keeps its own Escape
 * unless it sits inside `within` (a selector).
 */
export function useEscape(active: boolean, onEscape: () => void, within?: string) {
  const latest = useRef(onEscape);
  useEffect(() => {
    latest.current = onEscape;
  });
  useEffect(() => {
    if (!active) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented || e.isComposing) return;
      const target = e.target as HTMLElement | null;
      if (target?.closest?.(TEXT_FIELD) && !(within && target.closest(within))) return;
      if (document.querySelector('[aria-modal="true"], [role="menu"]')) return;
      e.preventDefault();
      latest.current();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [active, within]);
}

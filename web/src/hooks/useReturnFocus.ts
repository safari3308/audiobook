import { useEffect, type RefObject } from 'react';

const FOCUSABLE = 'button:not(:disabled), select:not(:disabled), input:not(:disabled), textarea:not(:disabled), a[href], [tabindex="0"]';

export const focusables = (root: HTMLElement | null): HTMLElement[] => Array.from(root?.querySelectorAll<HTMLElement>(FOCUSABLE) ?? []);

/**
 * For something that opens over the page and is mounted only while open: focus goes to `initial` (or the first
 * control inside `root`) and, when it closes, back to what had it, or to `fallback` when that is gone. Focus the
 * author has moved elsewhere in the meantime is left alone.
 */
export function useReturnFocus(root: RefObject<HTMLElement | null>, initial?: RefObject<HTMLElement | null>, fallback?: RefObject<HTMLElement | null>) {
  const whenGone = () => fallback?.current; // read when it closes, not when it opens
  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null;
    const element = root.current;
    (initial?.current ?? focusables(element)[0] ?? element)?.focus();
    return () => {
      const active = document.activeElement;
      if (active && active !== document.body && !element?.contains(active)) return;
      const back = opener && opener !== document.body && opener.isConnected ? opener : whenGone();
      back?.focus();
    };
    // Once per opening.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
}

import { useEffect, useRef, type RefObject } from 'react';
import { focusables } from './useReturnFocus';

/**
 * Keys of something modal while it is mounted: Escape closes it and Tab stays inside. It listens on the window,
 * because a control that becomes disabled drops the focus to the page.
 */
export function useModalKeys(root: RefObject<HTMLElement | null>, onClose: () => void) {
  const latest = useRef(onClose);
  useEffect(() => {
    latest.current = onClose;
  });
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !e.defaultPrevented) {
        e.preventDefault();
        latest.current();
      } else if (e.key === 'Tab') {
        const list = focusables(root.current);
        const active = document.activeElement;
        const edge = e.shiftKey ? list[0] : list.at(-1);
        if (active === edge || !root.current?.contains(active)) {
          e.preventDefault();
          (e.shiftKey ? list.at(-1) : list[0])?.focus();
        }
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [root]);
}

import { useLayoutEffect, useRef, type ReactNode } from 'react';
import { createPortal } from 'react-dom';

/**
 * Closes the page to input while something runs that typing must not overtake. Everything else is made inert:
 * covering it and taking the focus is not enough, because the selection stays in the editor, where an input
 * method, dictation or a drop can still write.
 */
export function BusyOverlay({ children }: { children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const others = [...document.body.children].filter((e) => e !== box.current && !e.hasAttribute('inert'));
    others.forEach((e) => e.setAttribute('inert', ''));
    window.getSelection()?.removeAllRanges();
    box.current?.focus();
    return () => others.forEach((e) => e.removeAttribute('inert'));
  }, []);
  return createPortal(
    <div
      ref={box}
      role="status"
      tabIndex={-1}
      onKeyDown={(e) => {
        e.preventDefault();
        e.stopPropagation();
      }}
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 text-sm"
    >
      {children}
    </div>,
    document.body
  );
}

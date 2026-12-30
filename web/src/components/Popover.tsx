import { useEffect, useRef, type ReactNode, type RefObject } from 'react';
import { useReturnFocus } from '../hooks/useReturnFocus';

interface Props {
  label: string;
  onClose: () => void;
  /** The button it belongs to: clicking it does not count as a click outside, and focus falls back to it. */
  trigger: RefObject<HTMLElement | null>;
  children: ReactNode;
  padding?: string;
  className?: string;
}

/**
 * A small panel under its button. Mount it only while it is open, inside a `relative` parent. It is not modal:
 * Escape, a click or tap outside and tabbing out of it close it.
 */
export function Popover({ label, onClose, trigger, children, padding = 'p-4', className = '' }: Props) {
  const root = useRef<HTMLDivElement>(null);
  useReturnFocus(root, undefined, trigger);
  const close = useRef(onClose);
  useEffect(() => {
    close.current = onClose;
  });
  useEffect(() => {
    const outside = (e: PointerEvent) => {
      const target = e.target as Node;
      if (!root.current?.contains(target) && !trigger.current?.contains(target)) close.current();
    };
    document.addEventListener('pointerdown', outside);
    return () => document.removeEventListener('pointerdown', outside);
  }, [trigger]);
  useEffect(() => {
    // On the document and before other listeners: the popover is the nearest thing to close wherever the focus is,
    // also when a control in it went away or was disabled with the focus on it.
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.isComposing || document.querySelector('[aria-modal="true"], [role="menu"]')) return;
      e.preventDefault();
      e.stopPropagation();
      close.current();
    };
    document.addEventListener('keydown', onKey, true);
    return () => document.removeEventListener('keydown', onKey, true);
  }, []);
  return (
    <div
      ref={root}
      role="dialog"
      aria-label={label}
      tabIndex={-1}
      onBlur={(e) => {
        if (e.relatedTarget && !e.currentTarget.contains(e.relatedTarget) && !trigger.current?.contains(e.relatedTarget)) onClose();
      }}
      className={`absolute right-0 top-full z-40 mt-2 rounded-xl border border-outline-variant bg-surface-container shadow-lg outline-none ${padding} ${className}`}
    >
      {children}
    </div>
  );
}

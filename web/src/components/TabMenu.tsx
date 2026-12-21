import { useEffect, useRef } from 'react';

export interface MenuAction {
  /** Unique within the menu (labels need not be: two Chapters can share a title). */
  id: string;
  label: string;
  onSelect: () => void;
  disabled?: boolean;
  /** Marks the entry that is current (the open tab in the overflow list). */
  current?: boolean;
}

interface Props {
  label: string;
  /** Viewport position of the menu's top-left corner. */
  x: number;
  y: number;
  actions: MenuAction[];
  onDismiss: () => void;
}

/** A small popup menu: arrow keys, Home and End move, Enter runs, Escape or a click outside dismisses. */
export function TabMenu({ label, x, y, actions, onDismiss }: Props) {
  const root = useRef<HTMLDivElement>(null);
  const items = () => Array.from(root.current?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') ?? []);

  useEffect(() => {
    const first = root.current?.querySelector<HTMLButtonElement>('button[aria-current="true"]:not(:disabled)') ?? items()[0];
    first?.focus();
    const outside = (e: MouseEvent) => {
      const target = e.target as Element;
      // The control that opens the menu toggles it itself.
      if (!root.current?.contains(target) && !target.closest?.('[data-menu-trigger]')) onDismiss();
    };
    document.addEventListener('mousedown', outside);
    return () => document.removeEventListener('mousedown', outside);
    // Focus and the outside listener are set up once per open menu.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  function onKeyDown(e: React.KeyboardEvent) {
    const list = items();
    const at = list.indexOf(document.activeElement as HTMLButtonElement);
    let to = -1;
    if (e.key === 'Escape') {
      e.preventDefault();
      onDismiss();
      return;
    }
    if (e.key === 'ArrowDown') to = (at + 1) % list.length;
    else if (e.key === 'ArrowUp') to = (at - 1 + list.length) % list.length;
    else if (e.key === 'Home') to = 0;
    else if (e.key === 'End') to = list.length - 1;
    else if (e.key === 'Tab') {
      onDismiss();
      return;
    }
    if (to >= 0) {
      e.preventDefault();
      list[to]?.focus();
    }
  }

  return (
    <div
      ref={root}
      role="menu"
      aria-label={label}
      onKeyDown={onKeyDown}
      className="fixed z-50 max-h-80 min-w-44 max-w-72 overflow-y-auto rounded-md border border-outline-variant bg-surface-container py-1 shadow-lg"
      style={{ left: x, top: y }}
    >
      {actions.map((a) => (
        <button
          key={a.id}
          type="button"
          role="menuitem"
          disabled={a.disabled}
          aria-current={a.current ? 'true' : undefined}
          onClick={() => {
            onDismiss();
            a.onSelect();
          }}
          className={`block w-full truncate px-3 py-1.5 text-left text-sm hover:bg-surface-high focus:bg-surface-high focus:outline-none disabled:opacity-40 ${a.current ? 'font-semibold text-primary' : ''}`}
        >
          {a.label}
        </button>
      ))}
    </div>
  );
}

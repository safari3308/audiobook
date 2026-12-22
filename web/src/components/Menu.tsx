import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode, type RefObject } from 'react';
import { createPortal } from 'react-dom';
import { Check, EllipsisVertical } from 'lucide-react';

export interface MenuAction {
  /** Unique within the menu (labels need not be: two Chapters can share a title). */
  id: string;
  label: string;
  onSelect: () => void;
  disabled?: boolean;
  /** Why the item cannot be used now. It is shown in the item, which stays reachable by keyboard but does nothing. */
  reason?: string;
  /** Marks the entry that is current (the open tab in the overflow list). */
  current?: boolean;
  /** Makes the item one of a set of choices, with a tick on the chosen one. */
  checked?: boolean;
  /** Deletes something: shown in the error colour. */
  danger?: boolean;
  /** Starts a new group: a line is drawn above the item. */
  separated?: boolean;
}

interface ListProps {
  label: string;
  /** Viewport position of the corner the menu grows from: its top left, or its top right with `align` "end". */
  x: number;
  y: number;
  align?: 'start' | 'end';
  /** Where the menu's bottom edge goes when it does not fit below `y` (the top of the button that opened it). */
  flipY?: number;
  actions: MenuAction[];
  /** Which item gets focus first. */
  startAt?: 'first' | 'last';
  /** The button that opened the menu: it toggles the menu itself, and the menu closes when it scrolls away. */
  trigger?: RefObject<HTMLElement | null>;
  onDismiss: () => void;
}

const MARGIN = 8;

/**
 * A popup menu: arrow keys, Home and End move, Enter runs, Escape or a click outside dismisses. It is drawn at the
 * end of the page, so a scrolling or transformed parent neither clips nor moves it.
 */
export function MenuList({ label, x, y, align = 'start', flipY, actions, startAt = 'first', trigger, onDismiss }: ListProps) {
  const root = useRef<HTMLDivElement>(null);
  const items = () => Array.from(root.current?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') ?? []);

  // Keeps the menu inside the window; its size is only known once it is drawn.
  useLayoutEffect(() => {
    const el = root.current;
    if (!el) return;
    const { offsetWidth: width, offsetHeight: height } = el;
    const left = align === 'end' ? x - width : x;
    const below = y + height + MARGIN <= window.innerHeight;
    const top = below ? y : flipY !== undefined && flipY - height >= MARGIN ? flipY - height : window.innerHeight - height - MARGIN;
    el.style.left = `${Math.max(MARGIN, Math.min(left, window.innerWidth - width - MARGIN))}px`;
    el.style.top = `${Math.max(MARGIN, top)}px`;
  });

  const dismiss = useRef(onDismiss);
  useEffect(() => {
    dismiss.current = onDismiss;
  });
  useEffect(() => {
    const list = items();
    const current = root.current?.querySelector<HTMLButtonElement>('button[aria-current="true"]:not(:disabled), button[aria-checked="true"]:not(:disabled)');
    (startAt === 'last' ? list.at(-1) : (current ?? list[0]))?.focus();
    const outside = (e: MouseEvent) => {
      const target = e.target as Element;
      if (root.current?.contains(target) || trigger?.current?.contains(target) || target.closest?.('[data-menu-trigger]')) return;
      dismiss.current();
    };
    const scrolled = (e: Event) => {
      if (trigger?.current && (e.target as Node).contains?.(trigger.current)) dismiss.current();
    };
    document.addEventListener('mousedown', outside);
    document.addEventListener('scroll', scrolled, true);
    return () => {
      document.removeEventListener('mousedown', outside);
      document.removeEventListener('scroll', scrolled, true);
    };
    // Focus and the listeners are set up once per open menu.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  function onKeyDown(e: KeyboardEvent) {
    const list = items();
    const at = list.indexOf(document.activeElement as HTMLButtonElement);
    let to = -1;
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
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

  return createPortal(
    <div
      ref={root}
      role="menu"
      aria-label={label}
      onKeyDown={onKeyDown}
      className="fixed z-50 max-h-[80vh] min-w-44 max-w-80 overflow-y-auto rounded-md border border-outline-variant bg-surface-container py-1 shadow-lg"
    >
      {actions.map((a) => (
        <div key={a.id} role="presentation" className={a.separated ? 'mt-1 border-t border-surface-highest pt-1' : undefined}>
          <button
            type="button"
            role={a.checked === undefined ? 'menuitem' : 'menuitemradio'}
            aria-checked={a.checked}
            disabled={a.disabled && !a.reason}
            aria-disabled={a.reason ? true : undefined}
            aria-current={a.current ? 'true' : undefined}
            tabIndex={-1}
            onClick={() => {
              if (a.reason) return;
              onDismiss();
              a.onSelect();
            }}
            className={`flex w-full items-center gap-2 px-3 py-1.5 text-left text-sm hover:bg-surface-high focus:bg-surface-high focus:outline-none disabled:opacity-40 ${a.current ? 'font-semibold text-primary' : ''} ${a.danger && !a.reason ? 'text-error' : ''}`}
          >
            {a.checked === undefined ? null : <Check aria-hidden="true" className={`size-4 shrink-0 text-primary ${a.checked ? '' : 'invisible'}`} />}
            <span className="min-w-0">
              <span className={`block ${a.reason ? 'opacity-50' : ''} ${a.current === undefined ? '' : 'truncate'}`}>{a.label}</span>
              {a.reason ? <span className="block text-xs text-on-surface-variant">{a.reason}</span> : null}
            </span>
          </button>
        </div>
      ))}
    </div>,
    document.body
  );
}

interface Props {
  /** Accessible name of the button and of the menu. */
  label: string;
  /** Tooltip; the label when left out. */
  title?: string;
  /** The items, worked out when the menu opens. */
  actions: () => MenuAction[];
  /** What the button shows; three dots when left out. */
  children?: ReactNode;
  className?: string;
  buttonRef?: RefObject<HTMLButtonElement | null>;
}

export const iconButton = 'flex size-8 shrink-0 items-center justify-center rounded-md text-on-surface-variant hover:bg-surface-high focus-visible:outline focus-visible:outline-primary';

/** A button that opens a menu, following the ARIA menu-button pattern. Closing gives focus back to the button. */
export function Menu({ label, title, actions, children, className = iconButton, buttonRef }: Props) {
  const own = useRef<HTMLButtonElement>(null);
  const button = buttonRef ?? own;
  const [open, setOpen] = useState<{ x: number; y: number; flipY: number; startAt: 'first' | 'last' } | null>(null);

  function show(startAt: 'first' | 'last') {
    const r = button.current?.getBoundingClientRect();
    if (r) setOpen({ x: r.right, y: r.bottom + 4, flipY: r.top - 4, startAt });
  }
  function close() {
    setOpen(null);
    button.current?.focus({ preventScroll: true });
  }

  return (
    <>
      <button
        ref={button}
        type="button"
        aria-label={label}
        title={title ?? label}
        aria-haspopup="menu"
        aria-expanded={open !== null}
        onClick={() => (open ? close() : show('first'))}
        onKeyDown={(e) => {
          if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
          if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
          e.preventDefault();
          show(e.key === 'ArrowDown' ? 'first' : 'last');
        }}
        className={className}
      >
        {children ?? <EllipsisVertical aria-hidden="true" className="size-4" />}
      </button>
      {open ? <MenuList label={label} x={open.x} y={open.y} flipY={open.flipY} align="end" startAt={open.startAt} trigger={button} actions={actions()} onDismiss={close} /> : null}
    </>
  );
}

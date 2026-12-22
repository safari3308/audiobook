import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { ChevronDown, X } from 'lucide-react';
import { useLingui } from '@lingui/react/macro';
import { MenuList, type MenuAction } from './Menu';

export interface TabItem {
  key: string;
  label: ReactNode;
  /** Plain-text name, for the close button, the overflow list and the tooltip. */
  title: string;
  icon?: ReactNode;
  /** A transient tab: the next open replaces it. */
  italic?: boolean;
  dimmed?: boolean;
}

interface Props {
  items: TabItem[];
  activeKey: string | null;
  onSelect: (key: string) => void;
  /** Accessible name of the tab strip. */
  label: string;
  /** Prefix of the tabs' DOM ids (`<idPrefix>-<key>`), for aria-labelledby on the panel. */
  idPrefix: string;
  /** Id of the panel the tabs control. */
  panelId?: string;
  /** Where the active tab's 2 px amber line sits. */
  line?: 'top' | 'bottom';
  /** `auto`: arrow keys also open the tab. `manual`: they only move focus; Enter opens (use for costly tabs). */
  activation?: 'auto' | 'manual';
  /** Shows a close button on hover and on the active tab, and closes on middle click and Delete. */
  onClose?: (key: string) => void;
  /** Right-click (or the context-menu key) menu for a tab. */
  menu?: (key: string) => MenuAction[];
  /** Adds the chevron that lists every tab. */
  overflowList?: boolean;
}

interface OpenMenu {
  kind: 'tab' | 'list';
  key?: string;
  x: number;
  y: number;
}

/** A flat, VS Code style tab strip following the ARIA tabs pattern. Used by the editor tabs, the Book drawer and the bottom panel. */
export function Tabs({ items, activeKey, onSelect, label, idPrefix, panelId, line = 'top', activation = 'auto', onClose, menu, overflowList = false }: Props) {
  const { t } = useLingui();
  const buttons = useRef(new Map<string, HTMLButtonElement>());
  const [open, setOpen] = useState<OpenMenu | null>(null);
  const chevron = useRef<HTMLButtonElement>(null);
  // Closing removes the focused button, which would drop focus to the page: hand it to the active tab instead.
  const pendingFocus = useRef(false);
  const stripFocused = useRef(false);
  const previousCount = useRef(items.length);
  const tabbable = items.some((i) => i.key === activeKey) ? activeKey : items[0]?.key;

  useEffect(() => {
    const removed = items.length < previousCount.current;
    previousCount.current = items.length;
    const lost = !document.activeElement || document.activeElement === document.body;
    if ((pendingFocus.current || (removed && stripFocused.current)) && lost) {
      const target = (activeKey ? buttons.current.get(activeKey) : undefined) ?? buttons.current.values().next().value ?? chevron.current;
      target?.focus();
    }
    pendingFocus.current = false;
  });

  useEffect(() => {
    if (activeKey) buttons.current.get(activeKey)?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' });
  }, [activeKey]);

  function move(to: number) {
    const item = items[to];
    if (!item) return;
    buttons.current.get(item.key)?.focus();
    if (activation === 'auto') onSelect(item.key);
  }

  function onKeyDown(e: KeyboardEvent<HTMLButtonElement>, index: number) {
    const last = items.length - 1;
    if (e.key === 'ArrowRight') move(index === last ? 0 : index + 1);
    else if (e.key === 'ArrowLeft') move(index === 0 ? last : index - 1);
    else if (e.key === 'Home') move(0);
    else if (e.key === 'End') move(last);
    else if (e.key === 'Delete' && onClose) closeTab(items[index].key);
    else return;
    e.preventDefault();
  }

  function closeTab(key: string) {
    pendingFocus.current = true;
    onClose?.(key);
  }

  function dismiss() {
    const { key, kind } = open ?? {};
    setOpen(null);
    if (key) {
      pendingFocus.current = true;
      buttons.current.get(key)?.focus();
    } else if (kind === 'list') chevron.current?.focus();
  }

  const actions: MenuAction[] =
    open?.kind === 'list'
      ? items.map((i) => ({ id: i.key, label: i.title, current: i.key === activeKey, onSelect: () => onSelect(i.key) }))
      : open?.key && menu
        ? menu(open.key)
        : [];

  return (
    <div className="flex h-[35px] shrink-0 border-b border-surface-high bg-surface-low">
      <div
        onFocus={() => {
          stripFocused.current = true;
        }}
        onBlur={(e) => {
          if (e.relatedTarget && !e.currentTarget.contains(e.relatedTarget as Node)) stripFocused.current = false;
        }}
        role="tablist"
        aria-label={label} className="flex min-w-0 flex-1 overflow-x-auto [scrollbar-width:none]">
        {items.map((item, index) => {
          const active = item.key === activeKey;
          return (
            <div
              key={item.key}
              role="presentation"
              onContextMenu={(e) => {
                if (!menu) return;
                e.preventDefault();
                setOpen({ kind: 'tab', key: item.key, x: e.clientX, y: e.clientY });
              }}
              className={`group relative flex min-w-0 shrink-0 items-center border-r border-surface-high ${active ? 'bg-background text-on-surface' : 'bg-surface-low text-on-surface-variant hover:bg-surface-container'} ${item.dimmed ? 'opacity-60' : ''}`}
            >
              {active ? <span aria-hidden="true" className={`absolute inset-x-0 h-0.5 bg-accent ${line === 'top' ? 'top-0' : 'bottom-0'}`} /> : null}
              <button
                ref={(el) => {
                  if (el) buttons.current.set(item.key, el);
                  else buttons.current.delete(item.key);
                }}
                type="button"
                role="tab"
                id={`${idPrefix}-${item.key}`}
                aria-selected={active}
                aria-controls={panelId}
                tabIndex={item.key === tabbable ? 0 : -1}
                title={item.title}
                onClick={() => onSelect(item.key)}
                onKeyDown={(e) => onKeyDown(e, index)}
                onMouseDown={(e) => {
                  if (e.button === 1) e.preventDefault(); // no autoscroll on middle click
                }}
                onAuxClick={(e) => {
                  if (e.button === 1 && onClose) {
                    e.preventDefault();
                    closeTab(item.key);
                  }
                }}
                className={`flex h-full min-w-0 max-w-52 items-center gap-1.5 text-sm focus-visible:outline focus-visible:-outline-offset-2 focus-visible:outline-primary ${onClose ? 'pl-3 pr-1' : 'px-3'} ${item.italic ? 'italic' : ''} ${active ? 'font-medium' : ''}`}
              >
                {item.icon}
                <span className="truncate">{item.label}</span>
              </button>
              {onClose ? (
                <button
                  type="button"
                  tabIndex={-1}
                  aria-label={t`Close ${item.title}`}
                  onClick={() => closeTab(item.key)}
                  className={`mr-1 flex size-5 shrink-0 items-center justify-center rounded hover:bg-surface-highest ${active ? '' : 'opacity-0 group-hover:opacity-100'}`}
                >
                  <X aria-hidden="true" className="size-3.5" />
                </button>
              ) : null}
            </div>
          );
        })}
      </div>
      {overflowList && items.length > 0 ? (
        <button
          ref={chevron}
          type="button"
          aria-label={t`Open tabs`}
          data-menu-trigger="true"
          aria-haspopup="menu"
          aria-expanded={open?.kind === 'list'}
          onClick={(e) => {
            const r = e.currentTarget.getBoundingClientRect();
            setOpen(open?.kind === 'list' ? null : { kind: 'list', x: Math.max(0, r.right - 260), y: r.bottom });
          }}
          className="flex w-8 shrink-0 items-center justify-center border-l border-surface-high text-on-surface-variant hover:bg-surface-container"
        >
          <ChevronDown aria-hidden="true" className="size-4" />
        </button>
      ) : null}
      {open && actions.length > 0 ? <MenuList label={open.kind === 'list' ? t`Open tabs` : t`Tab actions`} x={open.x} y={open.y} actions={actions} onDismiss={dismiss} /> : null}
    </div>
  );
}

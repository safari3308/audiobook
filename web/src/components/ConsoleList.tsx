import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { ChevronDown, ChevronRight, CircleAlert, Info, TriangleAlert } from 'lucide-react';
import { Link } from 'react-router-dom';
import { Plural, Trans, useLingui } from '@lingui/react/macro';
import { useLingui as useI18n } from '@lingui/react';
import type { ConsoleEntry } from '../api/console';
import { useFollowList } from '../hooks/useFollowList';
import { consoleMessage, levelNames, sourceNames } from '../lib/consoleMessage';

/** Where a row's Chapter leads: an action in this Book, an address in another, or nowhere when it is gone. */
export type ChapterTarget = { open: () => void } | { to: string; follow: (e: React.MouseEvent) => void } | null;

interface Props {
  entries: ConsoleEntry[];
  visible: boolean;
  chapterTarget: (e: ConsoleEntry) => ChapterTarget;
}

const levelLooks = {
  info: { Icon: Info, color: 'text-on-surface-variant' },
  warning: { Icon: TriangleAlert, color: 'text-primary' },
  error: { Icon: CircleAlert, color: 'text-error' },
};

const PAGE = 10;

/**
 * The rows of the Console, oldest first. One row is in the tab order; arrows, Page Up, Page Down, Home and End
 * move, Enter opens the details, Tab goes on to the Chapter link and out of the list.
 */
export function ConsoleList({ entries, visible, chapterTarget }: Props) {
  const { t } = useLingui();
  const { i18n } = useI18n();
  const [active, setActive] = useState(0);
  const [opened, setOpened] = useState<ReadonlySet<number>>(new Set());
  // The newest row is the one in the tab order until another is chosen, and again once that one is gone.
  const found = entries.findIndex((e) => e.seq === active);
  const after = active === 0 ? -1 : entries.findIndex((e) => e.seq > active);
  const current = found >= 0 ? found : after >= 0 ? after : entries.length - 1;
  const keys = entries.map((e) => e.seq);
  const { scroller, virtual, onScroll, unreadCount, toEnd, leave } = useFollowList(keys, entries[current]?.seq ?? 0, visible);

  const wantsFocus = useRef(false);
  /** A row of the list has the focus, so losing the row must not drop it to the page. */
  const held = useRef(false);
  // A click elsewhere gives the focus up, also on something that cannot take it: the row must not take it back.
  useEffect(() => {
    const away = (event: PointerEvent) => {
      if (!scroller.current?.contains(event.target as Node)) held.current = false;
    };
    document.addEventListener('pointerdown', away, true);
    return () => document.removeEventListener('pointerdown', away, true);
  }, [scroller]);
  useLayoutEffect(() => {
    if (!visible) held.current = false;
    const lost = held.current && (!document.activeElement || document.activeElement === document.body);
    if (!wantsFocus.current && !lost) return;
    const row = scroller.current?.querySelector<HTMLElement>(`[data-row="${entries[current]?.seq}"]`);
    if (row) {
      row.focus({ preventScroll: true });
      wantsFocus.current = false;
    } else if (lost) scroller.current?.focus({ preventScroll: true });
  });

  const move = (to: number) => {
    const index = Math.max(0, Math.min(entries.length - 1, to));
    wantsFocus.current = true;
    setActive(entries[index].seq);
    if (index === entries.length - 1) toEnd();
    else {
      leave(); // or the next entry would pull the list, and the row, away
      virtual.scrollToIndex(index, { align: 'auto' });
    }
  };
  const toggle = (e: ConsoleEntry) => {
    if (!e.details) return;
    setActive(e.seq);
    setOpened((all) => {
      const next = new Set(all);
      if (!next.delete(e.seq)) next.add(e.seq);
      return next;
    });
  };
  const onKeyDown = (event: KeyboardEvent<HTMLElement>, index: number) => {
    if (event.target !== event.currentTarget || event.altKey || event.ctrlKey || event.metaKey) return;
    const moves: Record<string, number> = { ArrowUp: index - 1, ArrowDown: index + 1, PageUp: index - PAGE, PageDown: index + PAGE, Home: 0, End: entries.length - 1 };
    if (event.key in moves) move(moves[event.key]);
    else if (event.key === 'Enter' || event.key === ' ') toggle(entries[index]);
    else return;
    event.preventDefault();
  };

  const chapter = (e: ConsoleEntry, tabbable: boolean): ReactNode => {
    if (!e.chapterTitle) return null;
    const target = chapterTarget(e);
    const look = 'max-w-48 shrink-0 truncate text-xs';
    const link = `${look} rounded text-primary underline focus-visible:outline focus-visible:outline-primary`;
    if (!target) return <span className={`${look} text-outline`}>{e.chapterTitle}</span>;
    if ('to' in target) {
      return (
        <Link to={target.to} onClick={target.follow} tabIndex={tabbable ? 0 : -1} className={link}>
          {e.chapterTitle}
        </Link>
      );
    }
    return (
      <button type="button" onClick={target.open} tabIndex={tabbable ? 0 : -1} className={link}>
        {e.chapterTitle}
      </button>
    );
  };

  return (
    <div className="relative flex min-h-24 flex-1 flex-col">
      <div
        ref={scroller}
        onScroll={onScroll}
        onWheel={(e) => {
          if (e.deltaY < 0 && e.currentTarget.scrollHeight > e.currentTarget.clientHeight) leave();
        }}
        onFocus={() => {
          held.current = true;
        }}
        onBlur={(e) => {
          if (e.relatedTarget && !e.currentTarget.contains(e.relatedTarget as Node)) held.current = false;
        }}
        tabIndex={entries.length === 0 ? 0 : -1}
        data-testid="console-scroller"
        className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden rounded-lg bg-surface-low focus-visible:outline focus-visible:outline-primary"
      >
        {entries.length === 0 ? (
          <p className="px-3 py-2 text-sm text-outline">
            <Trans>No entries to show.</Trans>
          </p>
        ) : null}
        <ul aria-label={t`Console entries`} className="relative w-full" style={{ height: virtual.getTotalSize() }}>
          {virtual.getVirtualItems().map((item) => {
            const e = entries[item.index];
            const open = opened.has(e.seq);
            const { Icon, color } = levelLooks[e.level] ?? levelLooks.info;
            return (
              // The position comes from the window: it is the one value that cannot be a class.
              <li key={item.key} ref={virtual.measureElement} data-index={item.index} aria-posinset={item.index + 1} aria-setsize={entries.length} className="absolute left-0 top-0 w-full" style={{ transform: `translateY(${item.start}px)` }}>
                <div
                  data-row={e.seq}
                  tabIndex={item.index === current ? 0 : -1}
                  onFocus={() => setActive(e.seq)}
                  onKeyDown={(event) => onKeyDown(event, item.index)}
                  className="flex min-w-0 items-start gap-2 px-2 py-1 text-sm focus-visible:outline focus-visible:outline-primary"
                >
                  {e.details ? (
                    <button type="button" tabIndex={-1} aria-expanded={open} aria-label={open ? t`Hide details` : t`Show details`} onClick={() => toggle(e)} className="flex size-5 shrink-0 items-center justify-center rounded hover:bg-surface-high">
                      {open ? <ChevronDown aria-hidden="true" className="size-4" /> : <ChevronRight aria-hidden="true" className="size-4" />}
                    </button>
                  ) : (
                    <span className="size-5 shrink-0" />
                  )}
                  <span className="shrink-0 font-mono text-xs leading-5 text-outline">{i18n.date(e.at, { timeStyle: 'medium' })}</span>
                  <span className={`flex w-24 shrink-0 items-center gap-1 text-xs leading-5 ${color}`}>
                    <Icon aria-hidden="true" className="size-3.5 shrink-0" />
                    {i18n._(levelNames[e.level] ?? levelNames.info)}
                  </span>
                  <span className="w-20 shrink-0 truncate text-xs leading-5 text-on-surface-variant">{sourceNames[e.source] ? i18n._(sourceNames[e.source]) : e.source}</span>
                  <span className="min-w-0 flex-1 break-words">{consoleMessage(i18n, e)}</span>
                  {chapter(e, item.index === current)}
                </div>
                {open ? <pre className="mx-9 mb-1 whitespace-pre-wrap break-words rounded bg-surface-high p-2 font-mono text-xs">{e.details}</pre> : null}
              </li>
            );
          })}
        </ul>
      </div>
      {unreadCount > 0 ? (
        <button type="button" onClick={toEnd} className="absolute bottom-2 left-1/2 min-h-8 -translate-x-1/2 rounded-full bg-primary px-4 text-xs font-semibold text-background focus-visible:outline focus-visible:outline-primary">
          <Plural value={unreadCount} one="# new entry" other="# new entries" />
        </button>
      ) : null}
    </div>
  );
}

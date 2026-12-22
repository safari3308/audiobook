import { useEffect, useLayoutEffect, useMemo, useRef, type KeyboardEvent } from 'react';
import { defaultRangeExtractor, useVirtualizer } from '@tanstack/react-virtual';
import { Trans, useLingui } from '@lingui/react/macro';
import type { HeadingGroup, HeadingRow } from '../lib/chapterCheck';

interface Props {
  groups: HeadingGroup[];
  /** Key of the active row or group; its place in the text is shown elsewhere. */
  active: string;
  onActive: (key: string) => void;
  onTick: (keys: string[], ticked: boolean) => void;
}

type Item = { key: string; group: HeadingGroup; row?: HeadingRow };

export const groupKey = (g: HeadingGroup) => `group:${g.chapterId}`;

const GROUP_HEIGHT = 36;
const ROW_LINE = 56;

/** Why a heading is not ticked by itself. */
export function Reason({ row }: { row: HeadingRow }) {
  const { number, reason } = row.match;
  switch (reason) {
    case 'inside':
      return <Trans>Inside a sentence</Trans>;
    case 'exists':
      return <Trans>Chapter {number} already exists</Trans>;
    case 'contents':
      return <Trans>Looks like a table of contents</Trans>;
    case 'order':
      return <Trans>Number out of order</Trans>;
    case 'text':
      return <Trans>Looks like running text</Trans>;
    default:
      return null;
  }
}

/**
 * The headings found, under the Chapter that holds them. It is one stop for the Tab key: the arrow keys, Home, End
 * and Page Up/Down move through it, Space ticks. Only the rows in view are drawn, and always the active one, so
 * scrolling with the mouse never drops the focus.
 */
export function HeadingList({ groups, active, onActive, onTick }: Props) {
  const { t } = useLingui();
  const items = useMemo(() => groups.flatMap((group): Item[] => [{ key: groupKey(group), group }, ...group.rows.map((row) => ({ key: row.key, group, row }))]), [groups]);
  const at = items.findIndex((i) => i.key === active);
  const scroller = useRef<HTMLDivElement>(null);
  const virtual = useVirtualizer({
    count: items.length,
    getScrollElement: () => scroller.current,
    estimateSize: (i) => (items[i].row ? ROW_LINE : GROUP_HEIGHT),
    getItemKey: (i) => items[i].key,
    overscan: 6,
    rangeExtractor: (range) => {
      const shown = defaultRangeExtractor(range);
      return at < 0 || shown.includes(at) ? shown : [...shown, at].sort((a, b) => a - b);
    },
  });
  // Another search or a split gives another list: start where the first suggestion is, with its Chapter above it.
  const list = groups.map(groupKey).join('|') + items.length;
  useEffect(() => {
    virtual.measure();
    if (at > 0) virtual.scrollToIndex(at - 1, { align: 'start' });
    // Only for a new list; moving through it scrolls by itself.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [list]);

  const moving = useRef(false);
  useLayoutEffect(() => {
    if (!moving.current) return;
    moving.current = false;
    virtual.scrollToIndex(at, { align: 'auto' });
    scroller.current?.querySelector<HTMLElement>(`[data-index="${at}"] input`)?.focus({ preventScroll: true });
  }, [at, virtual]);

  function onKeyDown(e: KeyboardEvent) {
    if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
    const page = Math.max(1, Math.floor((scroller.current?.clientHeight ?? 0) / ROW_LINE) - 1);
    const steps: Record<string, number> = { ArrowDown: at + 1, ArrowUp: at - 1, PageDown: at + page, PageUp: at - page, Home: 0, End: items.length - 1 };
    if (!(e.key in steps)) return;
    e.preventDefault();
    const to = Math.max(0, Math.min(items.length - 1, steps[e.key]));
    if (to === at) return;
    moving.current = true;
    onActive(items[to].key);
  }

  return (
    <div ref={scroller} onKeyDown={onKeyDown} tabIndex={-1} className="min-h-0 flex-1 overflow-y-auto outline-none" data-testid="heading-scroller">
      <div role="list" aria-label={t`Headings found`} className="relative w-full" style={{ height: virtual.getTotalSize() }}>
        {virtual.getVirtualItems().map((v) => {
          const { key, group, row } = items[v.index];
          const on = key === active;
          const position = { height: v.size, transform: `translateY(${v.start}px)` };
          const look = `absolute inset-x-0 top-0 flex items-center gap-3 px-4 has-[input:focus-visible]:outline has-[input:focus-visible]:-outline-offset-1 has-[input:focus-visible]:outline-primary ${on ? 'bg-surface-high' : 'hover:bg-surface-low'}`;
          if (!row) {
            const ticked = group.rows.filter((r) => r.ticked).length;
            const { title } = group;
            const all = group.rows.length;
            return (
              <div key={v.key} role="listitem" data-index={v.index} className={`${look} border-t border-surface-high`} style={position}>
                <input
                  type="checkbox"
                  tabIndex={on ? 0 : -1}
                  aria-label={t`All headings in ${title}`}
                  checked={ticked === all}
                  ref={(el) => {
                    if (el) el.indeterminate = ticked > 0 && ticked < all;
                  }}
                  onFocus={() => onActive(key)}
                  onChange={() => onTick(group.rows.map((r) => r.key), ticked < all)}
                  className="size-4 shrink-0 accent-accent"
                />
                <button type="button" tabIndex={-1} onClick={() => onActive(key)} className="min-w-0 flex-1 self-stretch truncate text-left text-sm font-semibold outline-none" title={title}>
                  {title}
                </button>
                <span className="shrink-0 text-xs text-on-surface-variant">
                  {ticked}/{all}
                </span>
              </div>
            );
          }
          const { match, title } = row;
          const note = `heading-note-${v.index}`;
          return (
            <div key={v.key} role="listitem" data-index={v.index} aria-current={on ? 'true' : undefined} className={`${look} pl-8`} style={position}>
              <input
                type="checkbox"
                tabIndex={on ? 0 : -1}
                aria-label={t`Split at ${title}`}
                aria-describedby={match.reason ? note : undefined}
                checked={row.ticked}
                onFocus={() => onActive(key)}
                onChange={() => onTick([key], !row.ticked)}
                className="size-4 shrink-0 accent-accent"
              />
              {/* The keyboard uses the checkbox: being on a row already shows its place. */}
              <button type="button" tabIndex={-1} onClick={() => onActive(key)} className="flex min-w-0 flex-1 flex-col justify-center self-stretch text-left outline-none">
                <span className="flex w-full items-baseline gap-3">
                  <span className="min-w-0 flex-1 truncate text-sm" title={title}>
                    {title}
                  </span>
                  {match.reason ? (
                    <span id={note} className="shrink-0 text-xs text-primary">
                      <Reason row={row} />
                    </span>
                  ) : null}
                </span>
                <span className="w-full truncate text-xs text-outline">
                  …{match.before.slice(-40)} <span aria-hidden="true" className="text-accent">|</span> {row.after}…
                </span>
              </button>
            </div>
          );
        })}
      </div>
    </div>
  );
}

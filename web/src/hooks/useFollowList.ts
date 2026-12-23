import { useCallback, useLayoutEffect, useRef, useState } from 'react';
import { defaultRangeExtractor, useVirtualizer, type Range } from '@tanstack/react-virtual';

/** How close to the end still counts as being at the end. */
const AT_END = 8;

/**
 * A windowed list that follows new rows only while it is scrolled to the end. Away from the end it stays on the
 * rows it shows, also when old ones are dropped, and counts what arrived. Row `active` stays mounted, so it
 * can keep the focus.
 */
export function useFollowList(keys: number[], active: number, visible: boolean) {
  const scroller = useRef<HTMLDivElement>(null);
  const [atEnd, setAtEnd] = useState(true);
  const following = useRef(true);
  /** Where the list was scrolled to at the last scroll, and how tall it was. */
  const seenAt = useRef({ top: 0, height: 0 });
  /** The newest key the author has been at the end with. */
  const [read, setRead] = useState(0);
  const last = keys.at(-1) ?? 0;
  if (atEnd && read !== last) setRead(last);
  const activeIndex = keys.indexOf(active);
  const virtual = useVirtualizer({
    count: keys.length,
    getScrollElement: () => scroller.current,
    estimateSize: () => 28,
    getItemKey: (i) => keys[i],
    overscan: 8,
    rangeExtractor: useCallback(
      (range: Range) => {
        const shown = defaultRangeExtractor(range);
        return activeIndex < 0 || shown.includes(activeIndex) ? shown : [...shown, activeIndex].sort((a, b) => a - b);
      },
      [activeIndex]
    ),
  });

  /** The first row on screen and how far it is scrolled past, to come back to it. */
  const anchor = useRef<{ key: number; offset: number } | null>(null);
  /** The author goes to older rows: stop following. */
  const leave = useCallback(() => {
    following.current = false;
    setAtEnd(false);
  }, []);
  const onScroll = () => {
    const el = scroller.current;
    if (!el) return;
    const end = el.scrollHeight - el.scrollTop - el.clientHeight <= AT_END;
    // Only the author going up leaves the end. Rows that turn out taller or shorter than estimated also move
    // the list or the end, and then the height of the list changes with it.
    const up = el.scrollTop < seenAt.current.top && el.scrollHeight === seenAt.current.height;
    seenAt.current = { top: el.scrollTop, height: el.scrollHeight };
    if (end) {
      following.current = true;
      setAtEnd(true);
    } else if (up) leave();
    const first = virtual.getVirtualItems().find((v) => v.end > el.scrollTop);
    anchor.current = first ? { key: keys[first.index], offset: el.scrollTop - first.start } : null;
  };

  const size = virtual.getTotalSize();
  const signature = `${keys[0] ?? 0}:${last}:${keys.length}`;
  // Stays at the end while following: also when rows turn out taller than estimated and when the list shows again.
  useLayoutEffect(() => {
    const el = scroller.current;
    if (!el || !visible) return;
    // Rows that all fit cannot be scrolled, so there is no way back to the end by hand.
    if (!following.current && el.clientHeight > 0 && el.scrollHeight <= el.clientHeight + AT_END) {
      following.current = true;
      setAtEnd(true);
    }
    if (!following.current) return;
    el.scrollTop = el.scrollHeight;
    // Noted here too, so that dragging the scrollbar up while rows arrive still counts as going up.
    seenAt.current = { top: el.scrollTop, height: el.scrollHeight };
  }, [signature, size, visible]);
  // Away from the end, rows dropped above must not move what is being read.
  useLayoutEffect(() => {
    const el = scroller.current;
    const kept = anchor.current;
    if (!el || !kept || following.current) return;
    const index = keys.findIndex((k) => k >= kept.key);
    const offset = index < 0 ? undefined : virtual.getOffsetForIndex(index, 'start')?.[0];
    if (offset !== undefined) el.scrollTop = offset + (keys[index] === kept.key ? kept.offset : 0);
    // Only when rows come or go: scrolling by hand must stay as it is.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [signature]);

  const toEnd = useCallback(() => {
    following.current = true;
    setAtEnd(true);
    const el = scroller.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, []);

  const unreadCount = atEnd ? 0 : keys.filter((k) => k > read).length;
  return { scroller, virtual, onScroll, unreadCount, toEnd, leave };
}

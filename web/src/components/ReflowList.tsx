import { useLayoutEffect, useRef, type KeyboardEvent } from 'react';
import { defaultRangeExtractor, useVirtualizer } from '@tanstack/react-virtual';
import { Plural, Trans, useLingui } from '@lingui/react/macro';
import type { ReflowChapter } from '../api/books';
import { useNumber } from '../hooks/useNumber';
import { breaksOf, isTicked, type Choices } from '../lib/reflow';

interface Props {
  chapters: ReflowChapter[];
  choices: Choices;
  titleOf: (chapterId: string) => string;
  hasAudio: (chapterId: string) => boolean;
  active: string;
  onActive: (chapterId: string) => void;
  onTick: (chapter: ReflowChapter, ticked: boolean) => void;
}

const HEIGHT = 48;

/**
 * The Chapters a Reflow changes. It is one stop for the Tab key: the arrow keys, Home, End and Page Up/Down move
 * through it, Space ticks. Only the rows in view are drawn, and always the active one.
 */
export function ReflowList({ chapters, choices, titleOf, hasAudio, active, onActive, onTick }: Props) {
  const { t } = useLingui();
  const number = useNumber();
  const scroller = useRef<HTMLDivElement>(null);
  const at = chapters.findIndex((c) => c.chapter === active);
  const virtual = useVirtualizer({
    count: chapters.length,
    getScrollElement: () => scroller.current,
    estimateSize: () => HEIGHT,
    getItemKey: (i) => chapters[i].chapter,
    overscan: 6,
    rangeExtractor: (range) => {
      const shown = defaultRangeExtractor(range);
      return at < 0 || shown.includes(at) ? shown : [...shown, at].sort((a, b) => a - b);
    },
  });

  const moving = useRef(false);
  useLayoutEffect(() => {
    if (!moving.current) return;
    moving.current = false;
    virtual.scrollToIndex(at, { align: 'auto' });
    scroller.current?.querySelector<HTMLElement>(`[data-index="${at}"] input`)?.focus({ preventScroll: true });
  }, [at, virtual]);

  function onKeyDown(e: KeyboardEvent) {
    if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
    const page = Math.max(1, Math.floor((scroller.current?.clientHeight ?? 0) / HEIGHT) - 1);
    const steps: Record<string, number> = { ArrowDown: at + 1, ArrowUp: at - 1, PageDown: at + page, PageUp: at - page, Home: 0, End: chapters.length - 1 };
    if (!(e.key in steps)) return;
    e.preventDefault();
    const to = Math.max(0, Math.min(chapters.length - 1, steps[e.key]));
    if (to === at) return;
    moving.current = true;
    onActive(chapters[to].chapter);
  }

  return (
    <div ref={scroller} onKeyDown={onKeyDown} tabIndex={-1} className="min-h-0 flex-1 overflow-y-auto outline-none" data-testid="reflow-scroller">
      <div role="list" aria-label={t`Chapters that change`} className="relative w-full" style={{ height: virtual.getTotalSize() }}>
        {virtual.getVirtualItems().map((v) => {
          const c = chapters[v.index];
          const on = c.chapter === active;
          const title = titleOf(c.chapter);
          const before = number(c.paragraphs);
          const after = number(c.paragraphs + breaksOf(choices, c).length);
          const note = `reflow-note-${v.index}`;
          return (
            <div
              key={v.key}
              role="listitem"
              data-index={v.index}
              aria-current={on ? 'true' : undefined}
              className={`absolute inset-x-0 top-0 flex items-center gap-3 px-4 has-[input:focus-visible]:outline has-[input:focus-visible]:-outline-offset-1 has-[input:focus-visible]:outline-primary ${on ? 'bg-surface-high' : 'hover:bg-surface-low'}`}
              style={{ height: v.size, transform: `translateY(${v.start}px)` }}
            >
              <input
                type="checkbox"
                tabIndex={on ? 0 : -1}
                aria-label={t`Reflow ${title}`}
                aria-describedby={note}
                checked={isTicked(choices, c, hasAudio(c.chapter))}
                onFocus={() => onActive(c.chapter)}
                onChange={(e) => onTick(c, e.target.checked)}
                className="size-4 shrink-0 accent-accent"
              />
              {/* The keyboard uses the checkbox: being on a row already shows the Chapter. */}
              <button type="button" tabIndex={-1} onClick={() => onActive(c.chapter)} className="flex min-w-0 flex-1 flex-col justify-center self-stretch text-left outline-none">
                <span className="w-full truncate text-sm" title={title}>
                  {title}
                </span>
                <span id={note} className="flex gap-3 text-xs text-on-surface-variant">
                  <span>
                    <Plural value={c.paragraphs + breaksOf(choices, c).length} one={`${before} → ${after} paragraph`} other={`${before} → ${after} paragraphs`} />
                  </span>
                  {hasAudio(c.chapter) ? (
                    <span className="text-primary">
                      <Trans>Has audio</Trans>
                    </span>
                  ) : null}
                </span>
              </button>
            </div>
          );
        })}
      </div>
    </div>
  );
}

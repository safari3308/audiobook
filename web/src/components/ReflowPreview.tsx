import { Fragment, useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import { defaultRangeExtractor, useVirtualizer } from '@tanstack/react-virtual';
import { Trans, useLingui } from '@lingui/react/macro';
import { booksApi, type ReflowChapter, type Sentence } from '../api/books';
import { useAsync } from '../hooks/useAsync';
import { pieces } from '../lib/marks';
import { previewRows, type Row } from '../lib/reflow';
import { marked, SceneBreak } from './MarkedText';

interface Props {
  bookId: string;
  chapter: ReflowChapter;
  removed: number[];
  onToggle: (at: number) => void;
  /** The Chapter's text is not the one the breaks were found in. */
  onStale: () => void;
}

const words = (sentences: Sentence[]) =>
  sentences.map((s, i) => (
    <Fragment key={s.id}>
      {i > 0 ? ' ' : null}
      {pieces(s.text, s.marks).map((piece, j) => marked(piece, piece.text, j))}
    </Fragment>
  ));

/** A Chapter as a Reflow would leave it, with every new break marked. The marks are one stop for the Tab key. */
export function ReflowPreview({ bookId, chapter, removed, onToggle, onStale }: Props) {
  const loaded = useAsync(async () => ({ key: `${chapter.chapter}:${chapter.version}`, text: await booksApi.chapter(bookId, chapter.chapter) }), `reflow:${bookId}:${chapter.chapter}:${chapter.version}`);
  const ready = loaded.status === 'ready' && loaded.data.key === `${chapter.chapter}:${chapter.version}` ? loaded.data.text : null;
  // The second half of a Chapter's version is that of its text.
  const stale = ready !== null && ready.version.split('.')[1] !== chapter.version.slice(0, 16);
  const told = useRef('');
  useEffect(() => {
    const key = `${chapter.chapter}:${chapter.version}`;
    if (!stale || told.current === key) return;
    told.current = key;
    onStale();
  }, [stale, chapter.chapter, chapter.version, onStale]);
  const rows = useMemo(() => (ready && !stale ? previewRows(ready.paragraphs, chapter.breaks, removed) : []), [ready, stale, chapter.breaks, removed]);

  if (loaded.status === 'error') {
    return (
      <p role="alert" className="px-4 py-2 text-sm text-error">
        <Trans>The chapter could not be loaded: {loaded.message}</Trans>
      </p>
    );
  }
  if (rows.length === 0) {
    return (
      <p role="status" className="px-4 py-2 text-sm text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }
  return <Paragraphs key={chapter.chapter} rows={rows} breaks={chapter.breaks} removed={removed} onToggle={onToggle} />;
}

function Paragraphs({ rows, breaks, removed, onToggle }: { rows: Row[]; breaks: number[]; removed: number[]; onToggle: (at: number) => void }) {
  const { t } = useLingui();
  const scroller = useRef<HTMLDivElement>(null);
  const [cursor, setCursor] = useState(breaks[0]);
  const at = rows.findIndex((r) => r.at === cursor || r.runs.some((run) => run.back === cursor));
  const virtual = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scroller.current,
    estimateSize: () => 110,
    getItemKey: (i) => rows[i].key,
    overscan: 4,
    rangeExtractor: (range) => {
      const shown = defaultRangeExtractor(range);
      return at < 0 || shown.includes(at) ? shown : [...shown, at].sort((a, b) => a - b);
    },
  });

  const [moves, setMoves] = useState(0);
  useLayoutEffect(() => {
    if (moves === 0) return;
    virtual.scrollToIndex(at, { align: 'auto' });
    scroller.current?.querySelector<HTMLElement>(`[data-break="${cursor}"]`)?.focus({ preventScroll: true });
    // Only when a key or a click moved; scrolling by hand must not pull the view back.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [moves]);

  function onKeyDown(e: KeyboardEvent) {
    if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
    const i = breaks.indexOf(cursor);
    const steps: Record<string, number> = { ArrowDown: i + 1, ArrowUp: i - 1, Home: 0, End: breaks.length - 1 };
    if (!(e.key in steps)) return;
    e.preventDefault();
    setCursor(breaks[Math.max(0, Math.min(breaks.length - 1, steps[e.key]))]);
    setMoves((n) => n + 1);
  }

  const mark = (position: number, text: Sentence[], block: boolean) => {
    const on = !removed.includes(position);
    const start = text[0].text.slice(0, 40);
    return (
      <button
        type="button"
        data-break={position}
        tabIndex={position === cursor ? 0 : -1}
        aria-pressed={on}
        onFocus={() => setCursor(position)}
        onClick={() => {
          setCursor(position);
          onToggle(position);
          setMoves((n) => n + 1);
        }}
        className={
          block
            ? 'flex min-h-7 w-full items-center gap-2 text-xs text-primary before:h-px before:flex-1 before:border-t before:border-dashed before:border-primary/50 after:h-px after:flex-1 after:border-t after:border-dashed after:border-primary/50'
            : 'mx-1 rounded bg-surface-high px-1.5 text-xs text-outline line-through'
        }
      >
        <span aria-hidden="true">¶</span> <Trans>New paragraph</Trans>
        <span className="sr-only">
          {' '}
          <Trans>before “{start}”</Trans>
        </span>
      </button>
    );
  };

  return (
    // Focusable, so the keyboard can scroll it.
    <div ref={scroller} onKeyDown={onKeyDown} tabIndex={0} role="group" aria-label={t`Chapter after the reflow`} className="min-h-0 flex-1 overflow-y-auto px-4 pb-4 focus-visible:outline focus-visible:-outline-offset-1 focus-visible:outline-primary">
      <div className="relative mx-auto w-full max-w-[800px]" style={{ height: virtual.getTotalSize() }}>
        {virtual.getVirtualItems().map((v) => {
          const row = rows[v.index];
          return (
            <div key={v.key} data-index={v.index} ref={virtual.measureElement} className="absolute inset-x-0 top-0 pb-3" style={{ transform: `translateY(${v.start}px)` }}>
              {row.at === undefined ? null : <div className="pb-1">{mark(row.at, row.runs[0].sentences, true)}</div>}
              {row.kind === 'break' ? (
                <SceneBreak />
              ) : (
                <p className={row.kind === 'heading' ? 'text-lg font-semibold' : row.kind === 'quote' ? 'border-l-2 border-surface-highest pl-3 italic' : 'leading-relaxed'}>
                  {row.runs.map((run) => (
                    <Fragment key={run.from}>
                      {run.back === undefined ? null : <> {mark(run.back, run.sentences, false)} </>}
                      {words(run.sentences)}
                    </Fragment>
                  ))}
                </p>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}

import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import { Link } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import type { ChapterStat } from '../api/books';
import type { ChapterNarration, NarrationJob } from '../api/narration';
import type { Gaps } from '../lib/chapterGaps';
import { visibleChapters } from '../lib/chapterFilter';
import { NarrationBadge } from './NarrationBadge';

interface Props {
  bookId: string;
  chapters: ChapterStat[];
  onToggleExcluded: (chapter: ChapterStat) => void;
  narration?: Record<string, ChapterNarration>;
  /** The current narration job, for the running chapter's progress. */
  job?: NarrationJob | null;
  /** Narrates the named chapters, replacing any audio they have. Omit to hide the buttons. */
  onNarrate?: (ids: string[], replace: boolean) => Promise<boolean> | void;
  /** Why narrating is unavailable right now; empty when it is available. */
  narrateBlocked?: string;
  /** Jumps in chapter numbers; when given, rows show their number and mark what follows a jump. */
  gaps?: Gaps;
  /** Show only the rows next to a jump. */
  onlyGaps?: boolean;
  /** Number of headings found inside each chapter by the last scan. */
  headings?: Map<string, number>;
  /** Splits one chapter at the headings found inside it. Omit to hide the row buttons. */
  onSplitHeadings?: (chapterId: string) => void;
  splitBusy?: boolean;
  /** Shows only Chapters whose title contains this text (ignoring case and diacritics). Selection still covers all Chapters. */
  query?: string;
  /** Chapter to keep in view (the one open in the editor). */
  currentId?: string;
  /** A plain click on a row opens the Chapter as a transient tab instead of following the link. Keep it stable. */
  onOpenChapter?: (chapterId: string) => void;
  /** A double click on a row opens the Chapter as a pinned tab. Keep it stable. */
  onPinChapter?: (chapterId: string) => void;
}

/** Fixed row height in px: the virtual list needs it. It fits a two-line title, the size line and the state pill. */
export const ROW_HEIGHT = 88;

export function ChapterList({ bookId, chapters, onToggleExcluded, narration, job, onNarrate, narrateBlocked = '', gaps, onlyGaps = false, headings, onSplitHeadings, splitBusy = false, currentId, query = '', onOpenChapter, onPinChapter }: Props) {
  const { t } = useLingui();
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const running = job?.state === 'running';
  const chosen = chapters.filter((c) => selected.has(c.id) && !c.excluded).map((c) => c.id);
  const toggleSelected = (id: string) =>
    setSelected((prev) => {
      const next = new Set(prev);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  const hasAudio = (id: string) => narration?.[id]?.state === 'ready' || narration?.[id]?.state === 'stale';
  // Chapters that already have audio are narrated again from scratch; the others reuse finished passages.
  const narrate = async (ids: string[]) => {
    const ok = await onNarrate?.(ids, ids.some(hasAudio));
    if (ok !== false) setSelected(new Set());
  };
  const percent = job && running && job.chapterChunksTotal ? Math.round(((job.chapterChunksDone ?? 0) / job.chapterChunksTotal) * 100) : undefined;
  const blocked = running ? t`Narration is running` : narrateBlocked;
  const rows = visibleChapters(chapters, query, onlyGaps ? gaps : undefined).map((c) => ({ c, index: chapters.indexOf(c) }));
  const renderRow = (c: ChapterStat, i: number) => {
        const before = gaps?.before.get(c.id);
        const after = gaps?.after.get(c.id);
        const found = headings?.get(c.id) ?? 0;
        return (
        <div key={c.id} role="listitem" aria-current={c.id === currentId ? 'true' : undefined} onDoubleClick={
            onPinChapter
              ? (e) => {
                  // Double clicking a checkbox or a button is two quick uses of it, not a request to pin.
                  if (!(e.target as HTMLElement).closest('button, input, label')) onPinChapter(c.id);
                }
              : undefined
          } className={`flex h-20 items-center gap-2 rounded-lg px-2 ${c.id === currentId ? 'bg-surface-high ring-1 ring-primary' : 'bg-surface-low'} ${before ? 'border-l-4 border-error' : ''}`}>
          {onNarrate ? (
            <input
              type="checkbox"
              checked={selected.has(c.id) && !c.excluded}
              disabled={c.excluded}
              aria-label={t`Select ${c.title}`}
              onChange={() => toggleSelected(c.id)}
              className="size-5"
            />
          ) : null}
          <span className="w-7 shrink-0 text-right text-xs text-outline">{i + 1}</span>
          {gaps ? <span className="w-10 shrink-0 text-right text-xs text-on-surface-variant">{gaps.numbers.get(c.id) ?? ''}</span> : null}
          <div className="min-w-0 flex-1">
            <Link
              to={`/books/${bookId}/chapters/${c.id}`}
              onClick={(e) => {
                // Modified clicks keep the browser's own behaviour (new tab, new window).
                if (!onOpenChapter || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
                e.preventDefault();
                onOpenChapter(c.id);
              }}
              className={`${before ? 'line-clamp-1' : 'line-clamp-2'} text-sm leading-tight ${c.excluded ? 'text-outline line-through' : 'text-primary'}`}>
              {c.title}
            </Link>
            {before ? (
              <p className="text-xs text-error">
                {'repeat' in before ? <Trans>Repeats chapter {before.repeat}</Trans> : <Trans>Missing chapters {before.from}–{before.to}</Trans>}
              </p>
            ) : null}
            <p className="truncate text-xs text-outline">
              <Trans>{c.characterCount} characters</Trans>
            </p>
            {narration ? (
              <p className="mt-0.5">
                <NarrationBadge status={narration[c.id]} percent={job?.chapterId === c.id ? percent : undefined} />
              </p>
            ) : null}
          </div>
          {onSplitHeadings && found > 0 && after ? (
            <button
              type="button"
              disabled={splitBusy}
              onClick={() => onSplitHeadings(c.id)}
              className="min-h-8 shrink-0 rounded-full bg-surface-high px-3 text-xs disabled:opacity-50"
            >
              <Trans>Split at headings ({found})</Trans>
            </button>
          ) : null}
          {onNarrate && !c.excluded ? (
            <button
              type="button"
              disabled={Boolean(blocked)}
              title={blocked}
              onClick={() => narrate([c.id])}
              className="min-h-8 shrink-0 rounded-full bg-surface-high px-3 text-xs disabled:opacity-50"
            >
              {hasAudio(c.id) ? (
                <Trans>Narrate again</Trans>
              ) : (
                <Trans>Narrate</Trans>
              )}
            </button>
          ) : null}
          <label className="flex min-h-8 items-center" title={t`Include`}>
            <input
              type="checkbox"
              checked={!c.excluded}
              aria-label={t`Include ${c.title}`}
              onChange={() => onToggleExcluded(c)}
              className="size-5"
            />
          </label>
        </div>
        );
  };
  return (
    <>
    {onNarrate && blocked ? (
      <p className="mb-2 text-sm text-on-surface-variant" role="note">
        {blocked}
      </p>
    ) : null}
    {onNarrate && chosen.length > 0 ? (
      <div className="mb-2 flex items-center gap-3">
        <button
          type="button"
          disabled={Boolean(blocked)}
          title={blocked}
          onClick={() => narrate(chosen)}
          className="min-h-8 rounded-full bg-accent px-4 text-sm font-semibold text-on-primary disabled:opacity-50"
        >
          <Trans>Narrate selected ({chosen.length})</Trans>
        </button>
        <button type="button" onClick={() => setSelected(new Set())} className="min-h-8 text-sm text-primary">
          <Trans>Clear selection</Trans>
        </button>
      </div>
    ) : null}
    <WindowedRows count={rows.length} currentKey={currentId} indexOf={(key) => rows.findIndex(({ c }) => c.id === key)} render={(i) => renderRow(rows[i].c, rows[i].index)} />
    </>
  );
}

interface WindowProps {
  count: number;
  /** Key of the row to keep in view; the list scrolls only when this changes, not when typing moves the row. */
  currentKey?: string;
  indexOf: (key: string) => number;
  render: (index: number) => ReactNode;
}

/** Renders only the rows in view (plus a small overscan) so thousands of Chapters stay fast. */
function WindowedRows({ count, currentKey, indexOf, render }: WindowProps) {
  const scroller = useRef<HTMLDivElement>(null);
  const virtual = useVirtualizer({ count, getScrollElement: () => scroller.current, estimateSize: () => ROW_HEIGHT, overscan: 8 });
  useEffect(() => {
    const index = currentKey ? indexOf(currentKey) : -1;
    if (index >= 0) virtual.scrollToIndex(index, { align: 'auto' });
    // Only when the open Chapter changes; scrolling by hand or typing in the search box must not move the list.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [currentKey]);
  return (
    <div ref={scroller} className="min-h-0 flex-1 overflow-y-auto" data-testid="chapter-scroller">
      <div role="list" className="relative w-full" style={{ height: virtual.getTotalSize() }}>
        {virtual.getVirtualItems().map((v) => (
          <div key={v.key} role="presentation" className="absolute inset-x-0 top-0 h-22" style={{ transform: `translateY(${v.start}px)` }}>
            {render(v.index)}
          </div>
        ))}
      </div>
    </div>
  );
}

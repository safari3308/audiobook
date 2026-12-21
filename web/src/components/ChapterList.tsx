import { useState } from 'react';
import { Link } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import type { ChapterStat } from '../api/books';
import type { ChapterNarration, NarrationJob } from '../api/narration';
import type { Gaps } from '../lib/chapterGaps';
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
}

export function ChapterList({ bookId, chapters, onToggleExcluded, narration, job, onNarrate, narrateBlocked = '', gaps, onlyGaps = false, headings, onSplitHeadings, splitBusy = false }: Props) {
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
          className="min-h-11 rounded-full bg-accent px-5 text-sm font-semibold text-on-primary disabled:opacity-50"
        >
          <Trans>Narrate selected ({chosen.length})</Trans>
        </button>
        <button type="button" onClick={() => setSelected(new Set())} className="min-h-11 text-sm text-primary">
          <Trans>Clear selection</Trans>
        </button>
      </div>
    ) : null}
    <ol className="grid gap-2">
      {chapters.map((c, i) => {
        const before = gaps?.before.get(c.id);
        const after = gaps?.after.get(c.id);
        if (onlyGaps && !before && !after) return null;
        const found = headings?.get(c.id) ?? 0;
        return (
        <li key={c.id} className={`flex items-center gap-3 rounded-xl bg-surface-low p-3 ${before ? 'border-l-4 border-error' : ''}`}>
          {onNarrate ? (
            <input
              type="checkbox"
              checked={selected.has(c.id) && !c.excluded}
              disabled={c.excluded}
              aria-label={t`Select ${c.title}`}
              onChange={() => toggleSelected(c.id)}
              className="size-6"
            />
          ) : null}
          <span className="w-8 text-right text-sm text-outline">{i + 1}</span>
          {gaps ? <span className="w-12 text-right text-sm text-on-surface-variant">{gaps.numbers.get(c.id) ?? ''}</span> : null}
          <div className="min-w-0 flex-1">
            <Link to={`/books/${bookId}/chapters/${c.id}`} className={`block truncate ${c.excluded ? 'text-outline line-through' : 'text-primary'}`}>
              {c.title}
            </Link>
            {before ? (
              <p className="text-xs text-error">
                {'repeat' in before ? <Trans>Repeats chapter {before.repeat}</Trans> : <Trans>Missing chapters {before.from}–{before.to}</Trans>}
              </p>
            ) : null}
            <p className="text-xs text-outline">
              <Trans>{c.characterCount} characters</Trans>
              {narration ? <> · <NarrationBadge status={narration[c.id]} percent={job?.chapterId === c.id ? percent : undefined} /></> : null}
            </p>
          </div>
          {onSplitHeadings && found > 0 && after ? (
            <button
              type="button"
              disabled={splitBusy}
              onClick={() => onSplitHeadings(c.id)}
              className="min-h-11 rounded-full bg-surface-high px-4 text-sm disabled:opacity-50"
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
              className="min-h-11 rounded-full bg-surface-high px-4 text-sm disabled:opacity-50"
            >
              {hasAudio(c.id) ? (
                <Trans>Narrate again</Trans>
              ) : (
                <Trans>Narrate</Trans>
              )}
            </button>
          ) : null}
          <label className="flex min-h-11 items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={!c.excluded}
              aria-label={t`Include ${c.title}`}
              onChange={() => onToggleExcluded(c)}
              className="size-5"
            />
            <Trans>Include</Trans>
          </label>
        </li>
        );
      })}
    </ol>
    </>
  );
}

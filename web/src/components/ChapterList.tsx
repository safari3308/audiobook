import { useState } from 'react';
import { Link } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import type { ChapterStat } from '../api/books';
import type { ChapterNarration, NarrationJob } from '../api/narration';
import { NarrationBadge } from './NarrationBadge';

interface Props {
  bookId: string;
  chapters: ChapterStat[];
  onToggleExcluded: (chapter: ChapterStat) => void;
  narration?: Record<string, ChapterNarration>;
  /** The current narration job, for the running chapter's progress. */
  job?: NarrationJob | null;
  /** Narrates the named chapters, replacing any audio they have. Omit to hide the buttons. */
  onNarrate?: (ids: string[]) => void;
  /** Why narrating is unavailable right now; empty when it is available. */
  narrateBlocked?: string;
}

export function ChapterList({ bookId, chapters, onToggleExcluded, narration, job, onNarrate, narrateBlocked = '' }: Props) {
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
  const narrate = (ids: string[]) => {
    onNarrate?.(ids);
    setSelected(new Set());
  };
  const percent = job && running && job.chapterChunksTotal ? Math.round(((job.chapterChunksDone ?? 0) / job.chapterChunksTotal) * 100) : undefined;
  const blocked = running ? t`Narration is running` : narrateBlocked;
  return (
    <>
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
      {chapters.map((c, i) => (
        <li key={c.id} className="flex items-center gap-3 rounded-xl bg-surface-low p-3">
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
          <span className="w-8 text-right text-sm text-outline">{i + 1}</span>
          <div className="min-w-0 flex-1">
            <Link to={`/books/${bookId}/chapters/${c.id}`} className={`block truncate ${c.excluded ? 'text-outline line-through' : 'text-primary'}`}>
              {c.title}
            </Link>
            <p className="text-xs text-outline">
              <Trans>{c.characterCount} characters</Trans>
              {narration ? <> · <NarrationBadge status={narration[c.id]} percent={job?.chapterId === c.id ? percent : undefined} /></> : null}
            </p>
          </div>
          {onNarrate && !c.excluded ? (
            <button
              type="button"
              disabled={Boolean(blocked)}
              title={blocked}
              onClick={() => narrate([c.id])}
              className="min-h-11 rounded-full bg-surface-high px-4 text-sm disabled:opacity-50"
            >
              {narration?.[c.id]?.state === 'ready' || narration?.[c.id]?.state === 'stale' ? (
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
      ))}
    </ol>
    </>
  );
}

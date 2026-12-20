import { Link } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import type { ChapterStat } from '../api/books';
import type { ChapterNarration } from '../api/narration';
import { NarrationBadge } from './NarrationBadge';

interface Props {
  bookId: string;
  chapters: ChapterStat[];
  onToggleExcluded: (chapter: ChapterStat) => void;
  narration?: Record<string, ChapterNarration>;
}

export function ChapterList({ bookId, chapters, onToggleExcluded, narration }: Props) {
  const { t } = useLingui();
  return (
    <ol className="grid gap-2">
      {chapters.map((c, i) => (
        <li key={c.id} className="flex items-center gap-3 rounded-xl bg-surface-low p-3">
          <span className="w-8 text-right text-sm text-outline">{i + 1}</span>
          <div className="min-w-0 flex-1">
            <Link to={`/books/${bookId}/chapters/${c.id}`} className={`block truncate ${c.excluded ? 'text-outline line-through' : 'text-primary'}`}>
              {c.title}
            </Link>
            <p className="text-xs text-outline">
              <Trans>{c.characterCount} characters</Trans>
              {narration ? <> · <NarrationBadge status={narration[c.id]} /></> : null}
            </p>
          </div>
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
  );
}

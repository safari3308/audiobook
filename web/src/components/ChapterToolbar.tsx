import { Link } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import type { ChapterStat } from '../api/books';

interface Props {
  bookId: string;
  chapterId: string;
  previous?: ChapterStat;
  next?: ChapterStat;
  pattern: string;
  onPattern: (value: string) => void;
  /** Why the pattern is unusable; empty when fine. */
  patternError: string;
  matchCount: number;
  /** Zero-based position of the current match, or -1 when there is none. */
  current: number;
  onStep: (delta: 1 | -1) => void;
  /** Matches a split can start at (the first paragraph never counts). */
  splittable: number;
  busy: boolean;
  onSplitAll: () => void;
}

const linkClass = 'inline-flex min-h-9 max-w-40 items-center truncate rounded-full px-2 text-sm';
const disabledClass = `${linkClass} opacity-40`;

/**
 * Sticky bar of a chapter page. The scroll area has 1.5rem of padding, so the bar sticks at -top-6 and pulls
 * itself up with -mt-6/pt-8: otherwise paragraphs scroll visibly in the gap above it. The search field takes its
 * own full row so the bar stays two rows high in a narrow column. It moves between chapters and searches the
 * paragraphs with a regular expression.
 */
export function ChapterToolbar(p: Props) {
  const { t } = useLingui();
  return (
    <div className="sticky -top-6 z-[5] -mx-6 -mt-6 flex flex-wrap items-center gap-x-1 gap-y-1 border-b border-surface-high bg-background/95 px-6 pb-2 pt-8 backdrop-blur">
      <nav aria-label={t`Chapters`} className="flex items-center gap-1">
        {p.previous ? (
          <Link to={`/books/${p.bookId}/chapters/${p.previous.id}`} title={p.previous.title} className={`${linkClass} text-primary`}>
            <Trans>← Previous chapter</Trans>
          </Link>
        ) : (
          <span aria-disabled="true" className={disabledClass}>
            <Trans>← Previous chapter</Trans>
          </span>
        )}
        {p.next ? (
          <Link to={`/books/${p.bookId}/chapters/${p.next.id}`} title={p.next.title} className={`${linkClass} text-primary`}>
            <Trans>Next chapter →</Trans>
          </Link>
        ) : (
          <span aria-disabled="true" className={disabledClass}>
            <Trans>Next chapter →</Trans>
          </span>
        )}
      </nav>
      <div className="flex w-full flex-wrap items-center gap-2">
        <Link to={`/books/${p.bookId}/preview/${p.chapterId}`} className={`${linkClass} text-primary`}>
          <Trans>Preview</Trans>
        </Link>
        <input
          type="search"
          aria-label={t`Search paragraphs (regular expression)`}
          placeholder={t`Search, e.g. ^Chương \\d+`}
          value={p.pattern}
          onChange={(e) => p.onPattern(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault();
              p.onStep(e.shiftKey ? -1 : 1);
            }
          }}
          className="min-h-9 min-w-40 flex-1 rounded-xl bg-surface-high px-3 text-sm"
        />
        {p.patternError ? (
          <span role="alert" className="text-sm text-error">
            {p.patternError === 'empty' ? t`Pattern matches empty text` : p.patternError}
          </span>
        ) : p.pattern ? (
          <span role="status" className="text-sm text-on-surface-variant">
            {p.matchCount === 0 ? t`No matches` : t`${p.current + 1} of ${p.matchCount}`}
          </span>
        ) : null}
        {p.matchCount > 0 ? (
          <>
            <button type="button" aria-label={t`Previous match`} className="min-h-9 rounded-full px-3 text-sm" onClick={() => p.onStep(-1)}>
              ↑
            </button>
            <button type="button" aria-label={t`Next match`} className="min-h-9 rounded-full px-3 text-sm" onClick={() => p.onStep(1)}>
              ↓
            </button>
          </>
        ) : null}
        {p.splittable > 0 ? (
          <button
            type="button"
            disabled={p.busy}
            className="min-h-9 rounded-full bg-accent px-4 text-sm font-semibold text-on-primary disabled:opacity-50"
            onClick={p.onSplitAll}
          >
            <Trans>Split at all matches ({p.splittable})</Trans>
          </button>
        ) : null}
      </div>
    </div>
  );
}

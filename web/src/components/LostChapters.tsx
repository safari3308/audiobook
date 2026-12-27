import { Plural, Trans, useLingui } from '@lingui/react/macro';
import { Link } from 'react-router-dom';
import type { LoseList, LostReason } from '../api/publish';

function Reason({ reason }: { reason: LostReason }) {
  if (reason === 'text') return <Trans>text changed</Trans>;
  if (reason === 'narrating') return <Trans>being narrated</Trans>;
  return <Trans>no audio</Trans>;
}

/**
 * The Chapters whose audio Listeners would lose, each with why. With `bookId` each one opens its Chapter; in
 * a dialog they are plain text.
 */
export function LostChapters({ lose, bookId }: { lose: LoseList; bookId?: string }) {
  const { t } = useLingui();
  const more = lose.count - lose.chapters.length;
  return (
    <div className="grid gap-1 text-sm">
      {/* Focusable, so that the keyboard can scroll it. */}
      <ul tabIndex={0} aria-label={t`Chapters that would lose their audio`} className="grid max-h-40 gap-1 overflow-y-auto text-on-surface">
        {lose.chapters.map((c) => (
          <li key={c.id}>
            {bookId ? (
              <Link to={`/books/${bookId}/chapters/${c.id}`} className="text-primary underline">
                {c.title}
              </Link>
            ) : (
              c.title
            )}{' '}
            <span className="text-on-surface-variant">
              (<Reason reason={c.reason} />)
            </span>
          </li>
        ))}
      </ul>
      {more > 0 ? (
        <p className="text-on-surface-variant">
          <Plural value={more} one="and # more" other="and # more" />
        </p>
      ) : null}
    </div>
  );
}

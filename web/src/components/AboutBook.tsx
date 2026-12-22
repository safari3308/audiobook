import { Trans } from '@lingui/react/macro';
import type { PublishedManifest } from '../api/library';
import { useRoleNames } from '../hooks/useRoleNames';

/**
 * Who made the Book, closed until asked for. The values come from imported files, so they are plain text
 * only: no HTML and nothing to click.
 */
export function AboutBook({ book }: { book: Pick<PublishedManifest, 'author' | 'contributors' | 'credits'> }) {
  const roles: Record<string, string> = useRoleNames();
  const contributors = book.contributors ?? [];
  if (contributors.length === 0 && !book.credits) return null;
  return (
    <details className="rounded-xl bg-surface-low px-3 text-sm">
      <summary className="min-h-11 cursor-pointer content-center font-medium">
        <Trans>About this Book</Trans>
      </summary>
      <div className="grid gap-3 pb-3">
        <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
          {book.author ? (
            <>
              <dt className="text-on-surface-variant">
                <Trans>Author</Trans>
              </dt>
              <dd className="min-w-0 wrap-anywhere">{book.author}</dd>
            </>
          ) : null}
          {contributors.map((c, i) => (
            <div key={i} className="contents">
              <dt className="text-on-surface-variant">{roles[c.role] ?? roles.ctb}</dt>
              <dd className="min-w-0 wrap-anywhere">{c.name}</dd>
            </div>
          ))}
        </dl>
        {book.credits ? <p className="whitespace-pre-wrap wrap-anywhere text-on-surface-variant">{book.credits}</p> : null}
      </div>
    </details>
  );
}

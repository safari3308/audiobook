import type { ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import { booksApi, type BookSummary } from '../api/books';
import type { BookRowStatus } from '../hooks/useBookStatuses';
import { useNumber } from '../hooks/useNumber';
import { Menu } from './Menu';

interface Props {
  books: BookSummary[];
  /** Narration and publish state per Book; a Book that is absent is still loading. */
  statuses: Map<string, BookRowStatus>;
  onDelete: (book: BookSummary) => void;
}

function Published({ state }: { state: BookRowStatus['published'] | undefined }) {
  if (state === 'published') return <Trans>Published</Trans>;
  if (state === 'changed') return <span className="text-primary"><Trans>Changed since</Trans></span>;
  if (state === 'none') return <Trans>Not published</Trans>;
  return <>—</>;
}

/** The Books table. Presentational. */
export function BookList({ books, statuses, onDelete }: Props) {
  const { t } = useLingui();
  const number = useNumber();
  const headings: ReactNode[] = [t`Book`, t`Language`, t`Chapters`, t`Narrated`, t`Published`];
  return (
    <div className="overflow-hidden rounded-xl bg-surface-low">
      <table className="w-full table-fixed text-left text-sm">
        <colgroup>
          <col />
          <col className="w-28" />
          <col className="w-28" />
          <col className="w-44" />
          <col className="w-40" />
          <col className="w-14" />
        </colgroup>
        <thead className="text-xs uppercase tracking-wide text-outline">
          <tr>
            {headings.map((h, i) => (
              <th key={i} scope="col" className="px-4 py-3 font-medium">
                {h}
              </th>
            ))}
            <th scope="col" className="py-3">
              <span className="sr-only">
                <Trans>Actions</Trans>
              </span>
            </th>
          </tr>
        </thead>
        <tbody>
          {books.map((b) => {
            const row = statuses.get(b.id);
            const done = number(row?.narrated?.done ?? 0);
            const total = number(row?.narrated?.total ?? 0);
            return (
              <tr key={b.id} className="border-t border-surface-high hover:bg-surface-container">
                <td className="px-4 py-2">
                  <div className="flex items-center gap-3">
                    {b.hasCover ? (
                      <img src={booksApi.coverUrl(b.id, b.updatedAt)} alt="" className="h-14 w-10 shrink-0 rounded-md object-cover" />
                    ) : (
                      <div aria-hidden="true" className="h-14 w-10 shrink-0 rounded-md bg-surface-high" />
                    )}
                    <div className="min-w-0">
                      <Link to={`/books/${b.id}`} title={b.title} className="block truncate font-semibold text-primary">
                        {b.title}
                      </Link>
                      <p className="truncate text-on-surface-variant">{b.author}</p>
                    </div>
                  </div>
                </td>
                <td className="px-4 py-2">
                  <span className="rounded-md bg-surface-high px-2 py-0.5 text-xs">{b.language.toUpperCase()}</span>
                </td>
                <td className="px-4 py-2 text-on-surface-variant">{number(b.chapterCount)}</td>
                <td className="px-4 py-2 text-on-surface-variant">{row?.narrated ? <Trans>{done} of {total}</Trans> : '—'}</td>
                <td className="px-4 py-2 text-on-surface-variant">
                  <Published state={row?.published} />
                </td>
                <td className="py-2 pr-3">
                  <Menu label={t`Actions for ${b.title}`} title={t`More actions`} actions={() => [{ id: 'delete', label: t`Delete`, danger: true, onSelect: () => onDelete(b) }]} />
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

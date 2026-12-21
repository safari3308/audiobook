import { Link } from 'react-router-dom';
import { Trans, Plural } from '@lingui/react/macro';
import { booksApi, type BookSummary } from '../api/books';

interface Props {
  books: BookSummary[];
  onDelete: (book: BookSummary) => void;
}

export function BookList({ books, onDelete }: Props) {
  if (books.length === 0) {
    return (
      <p className="text-sm text-on-surface-variant">
        <Trans>No books yet. Import one to get started.</Trans>
      </p>
    );
  }
  return (
    <div className="overflow-hidden rounded-2xl bg-surface-low">
      <table className="w-full text-left text-sm">
        <thead className="text-xs uppercase tracking-wide text-outline">
          <tr>
            <th scope="col" className="px-4 py-3 font-medium">
              <Trans>Book</Trans>
            </th>
            <th scope="col" className="px-4 py-3 font-medium">
              <Trans>Language</Trans>
            </th>
            <th scope="col" className="px-4 py-3 font-medium">
              <Trans>Chapters</Trans>
            </th>
            <th scope="col" className="px-4 py-3 text-right font-medium">
              <Trans>Actions</Trans>
            </th>
          </tr>
        </thead>
        <tbody>
          {books.map((b) => (
            <tr key={b.id} className="border-t border-surface-high">
              <td className="px-4 py-2">
                <div className="flex items-center gap-3">
                  {b.hasCover ? (
                    <img src={booksApi.coverUrl(b.id, b.updatedAt)} alt="" className="h-14 w-10 rounded-md object-cover" />
                  ) : (
                    <div aria-hidden className="h-14 w-10 rounded-md bg-surface-high" />
                  )}
                  <div className="min-w-0">
                    <Link to={`/books/${b.id}`} className="block truncate font-semibold text-primary">
                      {b.title}
                    </Link>
                    <p className="truncate text-on-surface-variant">{b.author}</p>
                  </div>
                </div>
              </td>
              <td className="px-4 py-2">
                <span className="rounded-md bg-surface-high px-2 py-0.5 text-xs">{b.language.toUpperCase()}</span>
              </td>
              <td className="px-4 py-2 text-on-surface-variant">
                <Plural value={b.chapterCount} one="# chapter" other="# chapters" />
              </td>
              <td className="px-4 py-2 text-right">
                <button type="button" onClick={() => onDelete(b)} className="min-h-9 rounded-lg px-3 text-error hover:bg-surface-high">
                  <Trans>Delete</Trans>
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

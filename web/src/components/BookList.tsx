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
    <ul className="grid gap-3">
      {books.map((b) => (
        <li key={b.id} className="flex items-center gap-4 rounded-2xl bg-surface-low p-4">
          {b.hasCover ? (
            <img src={booksApi.coverUrl(b.id, b.updatedAt)} alt="" className="h-20 w-14 rounded-lg object-cover" />
          ) : (
            <div aria-hidden className="h-20 w-14 rounded-lg bg-surface-high" />
          )}
          <div className="min-w-0 flex-1">
            <Link to={`/books/${b.id}`} className="block truncate font-semibold text-primary">
              {b.title}
            </Link>
            <p className="truncate text-sm text-on-surface-variant">{b.author}</p>
            <p className="text-xs text-outline">
              {b.language.toUpperCase()} · <Plural value={b.chapterCount} one="# chapter" other="# chapters" />
            </p>
          </div>
          <button type="button" onClick={() => onDelete(b)} className="min-h-11 rounded-full px-3 text-sm text-error">
            <Trans>Delete</Trans>
          </button>
        </li>
      ))}
    </ul>
  );
}

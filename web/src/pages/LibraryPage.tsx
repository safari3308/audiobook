import { Link } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';
import { fileUrl, libraryApi } from '../api/library';
import { useAsync } from '../hooks/useAsync';
import { formatClock } from '../lib/playback';
import { readIndex } from '../lib/offline';

function Cover({ id, cover, title }: { id: string; cover?: string; title: string }) {
  return cover ? (
    <img src={fileUrl(id, cover)} alt="" className="aspect-square w-full rounded-xl bg-surface-high object-cover" loading="lazy" />
  ) : (
    <div aria-hidden className="flex aspect-square w-full items-center justify-center rounded-xl bg-surface-high p-3 text-center text-sm text-on-surface-variant">
      {title}
    </div>
  );
}

/** Hosting home: the published Books. Offline, only downloaded Books are shown. */
export function LibraryPage() {
  const books = useAsync(() => libraryApi.list(), 'library');

  if (books.status === 'loading') {
    return (
      <p role="status" className="text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }
  if (books.status === 'error') {
    if (books.message.toLowerCase().includes('sign-in')) {
      return (
        <p role="alert" className="rounded-2xl bg-surface-low p-4 text-on-surface-variant">
          <Trans>Sign-in is not set up yet, so the Library is closed.</Trans>
        </p>
      );
    }
    const offline = Object.entries(readIndex());
    return (
      <div className="grid gap-4">
        <p role="alert" className="text-error">
          <Trans>Could not reach the server.</Trans>
        </p>
        {offline.length > 0 ? (
          <>
            <h2 className="font-semibold">
              <Trans>Downloaded books</Trans>
            </h2>
            <ul className="grid grid-cols-2 gap-4">
              {offline.map(([id, b]) => (
                <li key={id}>
                  <Link to={`/books/${id}`} className="grid gap-2">
                    <Cover id={id} cover={b.cover} title={b.title} />
                    <span className="font-medium">{b.title}</span>
                  </Link>
                </li>
              ))}
            </ul>
          </>
        ) : null}
      </div>
    );
  }
  if (books.data.length === 0) {
    return (
      <p className="text-on-surface-variant">
        <Trans>No books yet. Publish a book from Studio and it will appear here.</Trans>
      </p>
    );
  }
  return (
    <ul className="grid grid-cols-2 gap-4 sm:grid-cols-3">
      {books.data.map((b) => (
        <li key={b.id}>
          <Link to={`/books/${b.id}`} className="grid gap-2">
            <Cover id={b.id} cover={b.cover} title={b.title} />
            <span className="font-medium leading-tight">{b.title}</span>
            <span className="text-xs text-on-surface-variant">
              {b.author} · {formatClock(b.durationSeconds)}
            </span>
          </Link>
        </li>
      ))}
    </ul>
  );
}


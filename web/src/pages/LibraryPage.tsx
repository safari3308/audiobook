import { Link, useOutletContext, useSearchParams } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import { ApiError } from '../api/books';
import { fileUrl, libraryApi } from '../api/library';
import { useAsync } from '../hooks/useAsync';
import { booksInSeries, formatSeriesLabel, normalizeSeriesName } from '../lib/series';
import { isLibraryNotReadyCode } from '../lib/storageSettings';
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
  const { i18n } = useLingui();
  const [searchParams, setSearchParams] = useSearchParams();
  const activeSeries = normalizeSeriesName(searchParams.get('series') ?? '');
  const outlet = useOutletContext<{ me: { role?: string } | null } | undefined>();
  const isAdmin = outlet?.me?.role === 'admin';
  const books = useAsync(() => libraryApi.list(), 'library');

  if (books.status === 'loading') {
    return (
      <p role="status" className="text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }
  if (books.status === 'error') {
    const code = books.error instanceof ApiError ? books.error.code : undefined;
    if (isLibraryNotReadyCode(code)) {
      return (
        <div role="status" className="grid gap-3 rounded-2xl bg-surface-low p-4 text-sm text-on-surface-variant">
          {code === 'library_none' && isAdmin ? (
            <>
              <p>
                <Trans>No Storage is set up yet. Add the first Storage to start the Library.</Trans>
              </p>
              <Link
                to="/admin"
                className="inline-flex min-h-11 items-center justify-center justify-self-start rounded-full bg-accent px-5 font-semibold text-on-primary"
              >
                <Trans>Set up Storage</Trans>
              </Link>
            </>
          ) : (code === 'library_locked' || code === 'library_unreachable') && isAdmin ? (
            <>
              <p>
                {code === 'library_locked' ? (
                  <Trans>The Main Storage is locked. Enter its secrets again on the Admin page.</Trans>
                ) : (
                  <Trans>The Main Storage cannot be reached right now.</Trans>
                )}
              </p>
              <Link
                to="/admin"
                className="inline-flex min-h-11 items-center justify-center justify-self-start rounded-full bg-surface-high px-5 font-semibold text-on-surface"
              >
                <Trans>Open Admin</Trans>
              </Link>
            </>
          ) : (
            <p>
              {code === 'library_starting' ? (
                <Trans>The Library is starting…</Trans>
              ) : (
                <Trans>The Library is not ready yet. Please try again later.</Trans>
              )}
            </p>
          )}
        </div>
      );
    }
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
  const shown = activeSeries ? booksInSeries(books.data, activeSeries, i18n.locale) : books.data;
  const selectSeries = (name: string) => {
    const clean = normalizeSeriesName(name);
    if (clean) setSearchParams({ series: clean });
    else setSearchParams({});
  };
  return (
    <div className="grid gap-4">
      {activeSeries ? (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-surface-low px-3.5 py-2.5 text-sm">
          <span className="min-w-0 truncate font-medium">
            <Trans>Series: {activeSeries}</Trans>
          </span>
          <button
            type="button"
            onClick={() => selectSeries('')}
            className="min-h-8 shrink-0 rounded-full bg-surface-high px-3 text-xs font-medium text-primary"
          >
            <Trans>Show all books</Trans>
          </button>
        </div>
      ) : null}
      {shown.length === 0 ? (
        <p className="text-on-surface-variant">
          <Trans>No books found in this series.</Trans>
        </p>
      ) : (
        <ul className="grid grid-cols-2 gap-4 sm:grid-cols-3">
          {shown.map((b) => {
            const badge = formatSeriesLabel(b.series, b.seriesIndex);
            return (
              <li key={b.id} className="grid content-start gap-1.5">
                <Link to={`/books/${b.id}`} className="grid gap-2">
                  <Cover id={b.id} cover={b.cover} title={b.title} />
                  <span className="font-medium leading-tight">{b.title}</span>
                  <span className="text-xs text-on-surface-variant">
                    {b.author} · {formatClock(b.durationSeconds)}
                  </span>
                </Link>
                {badge && b.series ? (
                  <button
                    type="button"
                    title={badge}
                    onClick={() => selectSeries(b.series!)}
                    className="max-w-full justify-self-start truncate rounded-md bg-surface-high px-2 py-0.5 text-xs font-medium text-primary"
                  >
                    {badge}
                  </button>
                ) : null}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}


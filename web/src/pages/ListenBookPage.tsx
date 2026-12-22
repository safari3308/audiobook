import { useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';
import { fileUrl, libraryApi } from '../api/library';
import { AboutBook } from '../components/AboutBook';
import { DownloadButton } from '../components/DownloadButton';
import { useAsync } from '../hooks/useAsync';
import { readIndex } from '../lib/offline';
import { formatClock } from '../lib/playback';

/** One published Book: cover, chapters, play and download. */
export function ListenBookPage() {
  const { id = '' } = useParams();
  const book = useAsync(() => libraryApi.manifest(id), `manifest:${id}`);
  const [downloads] = useState(readIndex);

  if (book.status === 'loading') {
    return (
      <p role="status" className="text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }
  if (book.status === 'error') {
    return (
      <p role="alert" className="text-error">
        {book.message}
      </p>
    );
  }
  const m = book.data;
  return (
    <div className="grid gap-6">
      <Link to="/" className="text-sm text-primary">
        <Trans>← Library</Trans>
      </Link>
      <div className="flex gap-4">
        {m.cover ? (
          <img src={fileUrl(m.id, m.cover)} alt="" className="size-28 shrink-0 rounded-xl bg-surface-high object-cover" />
        ) : null}
        <div className="grid content-start gap-1">
          <h2 className="text-xl font-semibold leading-tight">{m.title}</h2>
          <p className="text-on-surface-variant">{m.author}</p>
          <p className="text-xs text-on-surface-variant">{formatClock(m.durationSeconds)}</p>
          {m.chapters.length > 0 ? (
            <Link
              to={`/books/${m.id}/chapters/${m.chapters[0].id}`}
              className="mt-2 inline-flex min-h-11 items-center justify-center rounded-full bg-accent px-5 text-sm font-semibold text-on-primary"
            >
              <Trans>Start listening</Trans>
            </Link>
          ) : null}
        </div>
      </div>
      <AboutBook book={m} />
      <ol className="grid gap-2">
        {m.chapters.map((c) => (
          <li
            key={c.id}
            className="flex items-center justify-between gap-3 rounded-xl bg-surface-low p-3 [contain-intrinsic-size:auto_4.25rem] [content-visibility:auto]"
          >
            <Link to={`/books/${m.id}/chapters/${c.id}`} className="grid min-h-11 flex-1 content-center">
              <span className="font-medium leading-tight">{c.title}</span>
              <span className="text-xs text-on-surface-variant">{formatClock(c.durationSeconds)}</span>
            </Link>
            <DownloadButton manifest={m} chapterId={c.id} initiallyDownloaded={Boolean(downloads[m.id]?.chapters[c.id])} />
          </li>
        ))}
      </ol>
    </div>
  );
}

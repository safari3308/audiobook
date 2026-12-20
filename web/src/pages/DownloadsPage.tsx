import { useState } from 'react';
import { Link } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';
import { Trash2 } from 'lucide-react';
import { libraryApi } from '../api/library';
import { readIndex, removeChapter, totalBytes } from '../lib/offline';

function megabytes(bytes: number) {
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

/** Chapters stored on this device. */
export function DownloadsPage() {
  const [index, setIndex] = useState(readIndex);
  const [error, setError] = useState('');
  const books = Object.entries(index);

  async function remove(bookId: string, chapterId: string) {
    setError('');
    try {
      const manifest = await libraryApi.manifest(bookId);
      await removeChapter(manifest, chapterId);
      setIndex(readIndex());
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  if (books.length === 0) {
    return (
      <p className="text-on-surface-variant">
        <Trans>Nothing is downloaded. Use the download button on a chapter to listen offline.</Trans>
      </p>
    );
  }
  return (
    <div className="grid gap-6">
      <p className="text-sm text-on-surface-variant">
        <Trans>Using {megabytes(totalBytes(index))} on this device.</Trans>
      </p>
      {error ? (
        <p role="alert" className="text-error">
          {error}
        </p>
      ) : null}
      {books.map(([bookId, b]) => (
        <section key={bookId} className="grid gap-2">
          <h3 className="font-semibold">{b.title}</h3>
          <ul className="grid gap-2">
            {Object.entries(b.chapters).map(([cid, c]) => (
              <li key={cid} className="flex items-center justify-between gap-3 rounded-xl bg-surface-low p-3">
                <Link to={`/books/${bookId}/chapters/${cid}`} className="grid min-h-11 flex-1 content-center">
                  <span className="font-medium leading-tight">{c.title}</span>
                  <span className="text-xs text-on-surface-variant">{megabytes(c.bytes)}</span>
                </Link>
                <button
                  type="button"
                  aria-label={`${c.title}: remove`}
                  onClick={() => remove(bookId, cid)}
                  className="flex min-h-11 min-w-11 items-center justify-center rounded-full text-error"
                >
                  <Trash2 size={18} aria-hidden />
                </button>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}

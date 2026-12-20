import { Link } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';
import { libraryApi, type LibraryItem } from '../api/library';
import { progressApi, type Progress } from '../api/progress';
import { useAsync } from '../hooks/useAsync';

interface Last {
  bookId: string;
  chapterId: string;
  title: string;
}

function readLast(): Last | null {
  try {
    const v = JSON.parse(localStorage.getItem('audiobook.last') ?? 'null') as Last | null;
    return v && v.bookId && v.chapterId ? v : null;
  } catch {
    return null;
  }
}

interface Entry {
  bookId: string;
  chapterId: string;
  title: string;
}

/** Books this Listener has started, most recent first, from the server; this device's last place when offline. */
export function ReadingPage() {
  const state = useAsync(async (): Promise<Entry[]> => {
    const [progress, library] = await Promise.all([progressApi.list(), libraryApi.list()]);
    const byId = new Map<string, LibraryItem>(library.map((b) => [b.id, b]));
    const entries: Entry[] = [];
    for (const p of progress as Progress[]) {
      const book = byId.get(p.bookId);
      const place = p.interaction ?? p.stopped;
      if (book && place) entries.push({ bookId: p.bookId, chapterId: place.chapterId, title: book.title });
    }
    return entries;
  }, 'reading');

  if (state.status === 'loading') {
    return (
      <p role="status" className="text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }
  let entries: Entry[] = state.status === 'ready' ? state.data : [];
  if (state.status === 'error') {
    const last = readLast();
    entries = last ? [last] : [];
  }
  if (entries.length === 0) {
    return (
      <p className="text-on-surface-variant">
        <Trans>You have not started a book yet.</Trans>
      </p>
    );
  }
  return (
    <ul className="grid gap-3">
      {entries.map((e) => (
        <li key={e.bookId}>
          <Link to={`/books/${e.bookId}/chapters/${e.chapterId}`} className="grid gap-1 rounded-2xl bg-surface-low p-4">
            <span className="text-xs text-on-surface-variant">
              <Trans>Continue</Trans>
            </span>
            <span className="font-semibold">{e.title}</span>
          </Link>
        </li>
      ))}
    </ul>
  );
}

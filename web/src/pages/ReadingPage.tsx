import { Link } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';
import { ReadingCard } from '../components/ReadingCard';
import { useSessionPlace } from '../hooks/useBookPlace';
import { useContinue } from '../hooks/useContinue';
import { useReadingList, type ReadingEntry } from '../hooks/useReadingList';
import { counting, listenAction } from '../lib/place';

/** One Book: the running session comes before the stored place. */
function Entry({ entry: { bookId, title, spot, place, ask, record, shown, chapterId } }: { entry: ReadingEntry }) {
  const session = useSessionPlace(bookId);
  const onContinue = useContinue();
  const stored = spot ? counting(spot.stopped, spot.interaction) : null;
  const counts = session ? { at: session.at, ask: false } : stored;
  const chapterCount = session?.chapterCount ?? spot?.chapterCount ?? 0;
  const lastAudioChapterNumber = session?.lastAudioChapterNumber ?? spot?.lastAudioChapterNumber ?? chapterCount;
  const audioLater = session?.audioLater ?? spot?.audioLater ?? false;
  const action = listenAction(counts, lastAudioChapterNumber);
  if ((!session && !spot) || !action) {
    // Nothing to place the Listener with, or nothing to play: the Chapter or the Book opens.
    return (
      <Link to={session || spot ? `/books/${bookId}` : `/books/${bookId}/chapters/${chapterId}`} className="grid gap-1 rounded-2xl bg-surface-low p-4">
        <span className="text-xs text-on-surface-variant">
          {session || spot ? <Trans>Read</Trans> : <Trans>Continue</Trans>}
        </span>
        <span className="font-semibold">{title}</span>
      </Link>
    );
  }
  return (
    <ReadingCard
      title={title}
      at={counts?.at ?? null}
      chapterCount={chapterCount}
      durationSeconds={session?.durationSeconds ?? spot?.durationSeconds ?? 0}
      audioLater={audioLater}
      action={action}
      onClick={() => onContinue({ bookId, action, ask, place, at: counts?.at, lastAudioChapterNumber, record, shown })}
    />
  );
}

/** Books this Listener has started, most recent first, from the server; from this device's memory when offline. */
export function ReadingPage() {
  const entries = useReadingList();
  if (!entries) {
    return (
      <p role="status" className="text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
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
          <Entry entry={e} />
        </li>
      ))}
    </ul>
  );
}

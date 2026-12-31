import { Link } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';
import { ReadingCard } from '../components/ReadingCard';
import { useSessionPlace } from '../hooks/useBookPlace';
import { useContinue } from '../hooks/useContinue';
import { useReadingList, type ReadingEntry } from '../hooks/useReadingList';
import { counting, listenAction } from '../lib/place';

/** One Book: the running session comes before the stored place. */
function Entry({ entry: { bookId, title, spot, place, ask, record, shown, chapterId, nextBook } }: { entry: ReadingEntry }) {
  const session = useSessionPlace(bookId);
  const onContinue = useContinue();
  const stored = spot ? counting(spot.stopped, spot.interaction) : null;
  // The session may be from before a publish that the spot knows of. Where the spot places the session's
  // Chapter, its numbers are all taken, so that old and new ones are never mixed.
  const key = (['stopped', 'interaction'] as const).find((k) => session && shown?.[k]?.chapterId === session.chapterId && spot?.[k]);
  const inSpot = key ? spot?.[key] : undefined;
  const newer = session && spot && inSpot ? spot : null;
  const chapterCount = newer?.chapterCount ?? session?.chapterCount ?? spot?.chapterCount ?? 0;
  const lastAudioChapterNumber = newer?.lastAudioChapterNumber ?? session?.lastAudioChapterNumber ?? spot?.lastAudioChapterNumber ?? chapterCount;
  const audioLater = newer?.audioLater ?? session?.audioLater ?? spot?.audioLater ?? false;
  const audioEndsForNow = newer?.audioEndsForNow ?? session?.audioEndsForNow ?? spot?.audioEndsForNow ?? audioLater;
  let at = session?.at;
  if (at && inSpot) {
    const chapterSeconds = inSpot.chapterDurationSeconds === 0 ? 0 : at.chapterSeconds;
    at = { ...inSpot, chapterSeconds, bookSeconds: inSpot.bookSeconds - inSpot.chapterSeconds + chapterSeconds };
  }
  const counts = at ? { at, ask: false } : stored;
  const outdated =
    session !== null &&
    newer !== null &&
    (chapterCount !== session.chapterCount || lastAudioChapterNumber !== session.lastAudioChapterNumber || audioLater !== session.audioLater);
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
    <div className="grid gap-2">
      <ReadingCard
        title={title}
        at={counts?.at ?? null}
        chapterCount={chapterCount}
        durationSeconds={newer?.durationSeconds ?? session?.durationSeconds ?? spot?.durationSeconds ?? 0}
        audioLater={audioLater}
        audioEndsForNow={audioEndsForNow}
        action={action}
        onClick={() => onContinue({ bookId, action, ask, place, at: counts?.at, located: spot, lastAudioChapterNumber, record, shown, outdated })}
      />
      {action === 'again' && !audioEndsForNow && nextBook ? (
        <Link to={`/books/${nextBook.id}`} className="justify-self-start px-2 text-xs font-medium text-primary">
          <Trans>Next book in series: {nextBook.title}</Trans>
        </Link>
      ) : null}
    </div>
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

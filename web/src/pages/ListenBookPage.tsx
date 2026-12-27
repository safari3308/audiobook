import { useState } from 'react';
import { Link, Navigate, useLocation, useNavigate, useParams } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';
import type { Bookmark } from '../api/bookmarks';
import { fileUrl, libraryApi, type PublishedManifest } from '../api/library';
import { AboutBook } from '../components/AboutBook';
import { AudioEndsHere } from '../components/AudioEndsHere';
import { AudioSoFar } from '../components/AudioSoFar';
import { Bookmarks } from '../components/Bookmarks';
import { CurrentChapterLink } from '../components/CurrentChapterLink';
import { ListenButton } from '../components/ListenButton';
import { ListenChapters } from '../components/ListenChapters';
import { PlaceLine } from '../components/PlaceLine';
import { useAsync } from '../hooks/useAsync';
import { useBookPlace, useSessionPlace } from '../hooks/useBookPlace';
import { useBookmarks } from '../hooks/useBookmarks';
import { startOf, useContinue } from '../hooks/useContinue';
import { useListenFromBookmark } from '../hooks/useListenFromBookmark';
import { audioSummary, firstAudio, nextAudio } from '../lib/audioChapters';
import { readIndex } from '../lib/offline';
import { listenAction, locatePlace } from '../lib/place';
import type { Pending } from '../lib/progress';
import { formatClock } from '../lib/playback';

/** One published Book: cover, where the Listener is, chapters, play and download. */
export function ListenBookPage() {
  const { id = '' } = useParams();
  // `keep`: never the manifest of the Book before, whose button would act on the wrong Book.
  const book = useAsync(() => libraryApi.manifest(id), `manifest:${id}`, { keep: true });
  // The Reading tab asks to start the Book, or to go on after a Chapter: it has no manifest to know which
  // Chapter that is.
  const state = useLocation().state as { start?: boolean; goOn?: string; shown?: Pending } | null;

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
  const next = state?.goOn ? nextAudio(m.chapters, state.goOn) : undefined;
  if (next) {
    return <Navigate to={`/books/${m.id}/chapters/${next.id}`} replace state={{ place: startOf(next), play: true, shown: state?.shown }} />;
  }
  const first = state?.start ? firstAudio(m.chapters) : undefined;
  if (first) {
    return <Navigate to={`/books/${m.id}/chapters/${first.id}`} replace state={{ play: true, shown: state?.shown }} />;
  }
  return <Book key={m.id} manifest={m} />;
}

function Book({ manifest: m }: { manifest: PublishedManifest }) {
  const [downloads] = useState(readIndex);
  const stored = useBookPlace(m);
  const currentId = stored.sessionChapterId ?? stored.counts?.place.chapterId ?? null;
  return (
    <div className="grid gap-6">
      <Link to="/" className="text-sm text-primary">
        <Trans>← Library</Trans>
      </Link>
      <div className="flex gap-4">
        {m.cover ? (
          <img src={fileUrl(m.id, m.cover)} alt="" className="size-28 shrink-0 rounded-xl bg-surface-high object-cover" />
        ) : null}
        <div className="grid min-w-0 flex-1 content-start gap-1">
          <h2 className="text-xl font-semibold leading-tight">{m.title}</h2>
          <p className="text-on-surface-variant">{m.author}</p>
          <p className="text-xs text-on-surface-variant">{formatClock(m.durationSeconds)}</p>
          <AudioSoFar chapters={m.chapters} />
        </div>
      </div>
      {firstAudio(m.chapters) ? <Listen manifest={m} stored={stored} /> : null}
      {currentId ? <CurrentChapterLink /> : null}
      <BookBookmarks manifest={m} stored={stored} />
      <AboutBook book={m} />
      <ListenChapters manifest={m} downloads={downloads} currentId={currentId} />
    </div>
  );
}

/** The button and the place under the title. It alone follows the session's position. */
function Listen({ manifest, stored }: { manifest: PublishedManifest; stored: ReturnType<typeof useBookPlace> }) {
  const session = useSessionPlace(manifest.id, manifest);
  const onContinue = useContinue();
  const counts = session ? { at: session.at, ask: false } : stored.counts;
  const chapterCount = session?.chapterCount ?? manifest.chapters.length;
  // From the page's manifest: it may be newer than the running session's.
  const { lastAudioChapterNumber, audioLater, endsForNow } = audioSummary(manifest.chapters);
  const action = session || stored.ready ? listenAction(counts, lastAudioChapterNumber) : null;
  return (
    <div className="-mt-3 grid gap-3">
      <ListenButton
        action={action}
        onClick={() => {
          if (!action) return;
          onContinue({
            bookId: manifest.id,
            action,
            ask: Boolean(counts?.ask),
            place: stored.counts?.place,
            at: counts?.at,
            located: {
              stopped: (stored.places?.stopped && locatePlace(manifest, stored.places.stopped)) || undefined,
              interaction: (stored.places?.interaction && locatePlace(manifest, stored.places.interaction)) || undefined,
            },
            lastAudioChapterNumber,
            record: stored.record,
            shown: stored.places,
            manifest,
            unsure: stored.unsure,
          });
        }}
      />
      {action === 'again' && endsForNow ? <AudioEndsHere /> : null}
      {counts ? (
        <PlaceLine at={counts.at} chapterCount={chapterCount} durationSeconds={session?.durationSeconds ?? manifest.durationSeconds} audioLater={audioLater} />
      ) : null}
    </div>
  );
}

/** Opening a Bookmark shows its Chapter at that Sentence, without playing. */
function BookBookmarks({ manifest, stored }: { manifest: PublishedManifest; stored: ReturnType<typeof useBookPlace> }) {
  const navigate = useNavigate();
  const listen = useListenFromBookmark(manifest);
  const { bookmarks, add, remove, status, problem } = useBookmarks(manifest.id);
  const open = ({ chapterId, sentenceId, sentenceIndex }: Bookmark) =>
    navigate(`/books/${manifest.id}/chapters/${chapterId}`, { state: { show: { sentenceId, sentenceIndex } } });
  return (
    <Bookmarks
      manifest={manifest}
      bookmarks={bookmarks}
      status={status}
      problem={problem}
      onAdd={add}
      onRemove={remove}
      onOpen={open}
      onListen={(b) => listen(b, { record: stored.record, shown: stored.places })}
    />
  );
}

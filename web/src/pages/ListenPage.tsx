import { useLayoutEffect } from 'react';
import { Link, Navigate, useNavigationType, useParams } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import { libraryApi, type ChapterRef, type PublishedManifest } from '../api/library';
import { NoAudioLabel } from '../components/NoAudioLabel';
import { useArrival } from '../hooks/useArrival';
import { useAsync } from '../hooks/useAsync';
import { useChapterContent } from '../hooks/useChapterContent';
import { useChapterSessionOf, useListening } from '../hooks/useListeningSession';
import { useSeriesNeighbors } from '../hooks/useSeriesNeighbors';
import { hasAudio } from '../lib/audioChapters';
import { movedOnFrom, openListening, setFollowing } from '../lib/listeningSession';
import { ChapterView } from './ChapterView';

/** Reader and player for one Chapter; a page to read for a Chapter without audio. */
export function ListenPage() {
  const { id = '', cid = '' } = useParams();
  // `keep`: never the manifest of the Book before, which may have a Chapter of the same id.
  const manifest = useAsync(() => libraryApi.manifest(id), `manifest:${id}`, { keep: true });
  // History that leads back to a Chapter the session has moved on from shows where the session is now, and
  // the audio goes on. A link or a button opens what it names.
  const current = useNavigationType() === 'POP' ? movedOnFrom(id, cid) : null;
  if (current) return <Navigate to={`/books/${id}/chapters/${current}`} replace />;

  if (manifest.status === 'loading') {
    return (
      <p role="status" className="text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }
  if (manifest.status === 'error') {
    return (
      <p role="alert" className="text-error">
        {manifest.message}
      </p>
    );
  }
  const chapter = manifest.data.chapters.find((c) => c.id === cid);
  if (!chapter) {
    return (
      <div className="grid justify-items-start gap-3">
        <p role="alert" className="text-error">
          <Trans>This chapter is not in the book.</Trans>
        </p>
        <Link to={`/books/${manifest.data.id}`} className="min-h-11 content-center text-primary">
          <Trans>Show the chapters</Trans>
        </Link>
      </div>
    );
  }
  // One instance per Chapter, so nothing of the previous one (arrival, dictionary) stays.
  const key = `${manifest.data.id}:${chapter.id}`;
  if (!hasAudio(chapter)) return <ReadingOnly key={key} manifest={manifest.data} chapter={chapter} />;
  return <Listening key={key} manifest={manifest.data} chapter={chapter} />;
}

interface Props {
  manifest: PublishedManifest;
  chapter: ChapterRef;
}

function Listening({ manifest, chapter }: Props) {
  const { i18n } = useLingui();
  const arrived = useArrival();
  const isFinal = manifest.chapters.at(-1)?.id === chapter.id;
  const { next: nextBook } = useSeriesNeighbors(manifest, isFinal, i18n.locale);

  // Before paint, so the page never shows without its session.
  useLayoutEffect(
    () => {
      const release = openListening({ manifest, chapter, arrived });
      // Back on the session's Chapter, the page goes to where the audio is; not when it was opened to look at
      // a Sentence, which following would leave at once.
      setFollowing(!arrived?.show);
      return release;
    },
    // The session is asked for on arriving; this page is one per Chapter.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    []
  );

  const useSession = useChapterSessionOf(manifest.id, chapter.id);
  const actions = useSession((v) => v.actions, null);
  const textStatus = useSession((v) => v.textStatus, 'loading');
  const content = useSession((v) => v.content, null);
  const textError = useSession((v) => v.textError, '');
  const activeId = useSession((v) => v.activeId, null);
  const following = useListening((s) => s.following);

  return (
    <ChapterView
      manifest={manifest}
      chapter={chapter}
      status={textStatus}
      text={content?.text ?? null}
      error={textError}
      show={arrived?.show ?? null}
      activeId={activeId}
      following={following}
      onListenFrom={(sentenceId) => actions?.seekToSentence(sentenceId)}
      nextBook={nextBook}
    />
  );
}

/**
 * A Chapter without audio. It opens no session, so audio of another Chapter goes on and the player bar keeps
 * controlling that one, and it saves no place.
 */
function ReadingOnly({ manifest, chapter }: Props) {
  const { i18n } = useLingui();
  const arrived = useArrival();
  const content = useChapterContent(manifest.id, chapter);
  const isFinal = manifest.chapters.at(-1)?.id === chapter.id;
  const { next: nextBook } = useSeriesNeighbors(manifest, isFinal, i18n.locale);
  // A saved place in a Chapter that lost its audio leads here: its Sentence is shown.
  // Without an id the Sentence at its position is shown.
  const lost = arrived?.place ? { sentenceId: arrived.place.sentenceId ?? '', sentenceIndex: arrived.place.sentenceIndex } : null;
  return (
    <ChapterView
      manifest={manifest}
      chapter={chapter}
      status={content.status}
      text={content.status === 'ready' ? content.data.text : null}
      error={content.status === 'error' ? content.message : ''}
      show={arrived?.show ?? lost}
      note={
        <p className="text-sm text-on-surface-variant">
          <NoAudioLabel noAudio={chapter.noAudio} />
        </p>
      }
      nextBook={nextBook}
    />
  );
}

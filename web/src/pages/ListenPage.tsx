import { useCallback, useEffect, useLayoutEffect, useState } from 'react';
import { Link, Navigate, useLocation, useNavigate, useNavigationType, useParams } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import { libraryApi, type ChapterRef, type PublishedManifest } from '../api/library';
import { DictionaryPanel } from '../components/DictionaryPanel';
import { Reader } from '../components/Reader';
import { useAsync } from '../hooks/useAsync';
import { useChapterSessionOf, useListening } from '../hooks/useListeningSession';
import { useReaderSettings } from '../hooks/useReaderSettings';
import { movedOnFrom, openListening, setFollowing, type Arrival } from '../lib/listeningSession';

/** Reader and player for one Chapter. */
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
  return <Listening key={`${manifest.data.id}:${chapter.id}`} manifest={manifest.data} chapter={chapter} />;
}

interface Props {
  manifest: PublishedManifest;
  chapter: ChapterRef;
}

function Listening({ manifest, chapter }: Props) {
  const { t } = useLingui();
  const navigate = useNavigate();
  const [settings] = useReaderSettings();

  // State travels with in-player navigation: keep playing, or go to a chosen place.
  // Read once and then removed from the history entry, so a reload does not repeat it.
  const location = useLocation();
  const [arrived] = useState(() => (location.state as Arrival | null) ?? null);
  useEffect(() => {
    if (arrived) navigate(location.pathname, { replace: true, state: null });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Before paint, so the page never shows without its session.
  useLayoutEffect(
    () => {
      const release = openListening({ manifest, chapter, arrived });
      // Back on the session's Chapter, the page goes to where the audio is.
      setFollowing(true);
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

  const [lookingUp, setLookingUp] = useState(false);
  const [lookup, setLookup] = useState<{ word: string; n: number } | null>(null);
  const askWord = useCallback((word: string) => setLookup((l) => ({ word, n: (l?.n ?? 0) + 1 })), []);

  useEffect(() => {
    if (!following || !activeId) return;
    document.getElementById(`s-${activeId}`)?.scrollIntoView?.({ block: 'center', behavior: 'smooth' });
  }, [activeId, following]);

  return (
    // The column may be narrower than its longest line, so a long title is cut instead of widening the page.
    <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
      <div className="flex items-center justify-between gap-3">
        <Link to={`/books/${manifest.id}`} className="shrink-0 whitespace-nowrap text-sm text-primary">
          <Trans>← Chapters</Trans>
        </Link>
        <span className="min-w-0 truncate text-sm text-on-surface-variant">{manifest.title}</span>
      </div>
      <h2 className="text-xl font-semibold leading-tight">{chapter.title}</h2>

      <div className="flex flex-wrap items-center gap-3">
        <button
          type="button"
          aria-pressed={lookingUp}
          onClick={() => {
            setLookingUp(!lookingUp);
            setLookup(null);
          }}
          className="min-h-11 rounded border border-outline px-3 text-sm aria-pressed:bg-accent aria-pressed:text-on-primary"
        >
          <Trans>Look up words</Trans>
        </button>
      </div>

      {lookup ? <DictionaryPanel lang={manifest.language} request={lookup} onClose={() => setLookup(null)} /> : null}

      {textStatus === 'loading' ? (
        <p role="status" className="text-on-surface-variant">
          <Trans>Loading the text…</Trans>
        </p>
      ) : null}
      {textStatus === 'error' ? (
        <p role="alert" className="text-sm text-error">
          {textError}
        </p>
      ) : null}
      {content ? (
        <div
          onWheel={() => setFollowing(false)}
          onTouchMove={() => setFollowing(false)}
          className="relative"
          aria-label={t`Chapter text`}
        >
          <Reader
            text={content.text}
            activeId={activeId}
            settings={settings}
            onSeek={(id) => actions?.seekToSentence(id)}
            onWord={lookingUp ? askWord : undefined}
          />
        </div>
      ) : null}
    </div>
  );
}

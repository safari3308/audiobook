import { useCallback, useEffect, useLayoutEffect, useState } from 'react';
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import { libraryApi, type ChapterRef, type PublishedManifest } from '../api/library';
import { PlaybackError } from '../components/PlaybackError';
import { PlayerControls } from '../components/PlayerControls';
import { ConflictDialog, ResumeBanner } from '../components/ProgressPrompts';
import { TimerControls } from '../components/TimerControls';
import { DictionaryPanel } from '../components/DictionaryPanel';
import { Reader } from '../components/Reader';
import { useAsync } from '../hooks/useAsync';
import { useChapterSessionOf, useListening } from '../hooks/useListeningSession';
import { loadSpeed } from '../hooks/usePlayer';
import { useReaderSettings } from '../hooks/useReaderSettings';
import { openListening, setFollowing, type Arrival } from '../lib/listeningSession';

const LAST_KEY = 'audiobook.last';

/** Reader and player for one Chapter. */
export function ListenPage() {
  const { id = '', cid = '' } = useParams();
  // `keep`: never the manifest of the Book before, which may have a Chapter of the same id.
  const manifest = useAsync(() => libraryApi.manifest(id), `manifest:${id}`, { keep: true });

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

/** The player of the session on this Chapter. Alone here, so that the audio position redraws only this. */
function SessionPlayer({ manifest, chapter }: Props) {
  const useSession = useChapterSessionOf(manifest.id, chapter.id);
  const actions = useSession((v) => v.actions, null);
  const index = manifest.chapters.findIndex((c) => c.id === chapter.id);
  const playing = useSession((v) => v.playing, false);
  const loading = useSession((v) => v.loading, true);
  const time = useSession((v) => v.time, 0);
  const duration = useSession((v) => v.duration, 0);
  const speed = useSession((v) => v.speed, loadSpeed());
  return (
    <PlayerControls
      playing={playing}
      loading={loading}
      time={time}
      duration={duration}
      speed={speed}
      hasPrevious={index > 0}
      hasNext={index < manifest.chapters.length - 1}
      onToggle={() => actions?.toggle()}
      onSeek={(t) => actions?.seekTo(t)}
      onSkip={(delta) => actions?.skip(delta)}
      onSpeed={(value) => actions?.setSpeed(value)}
      onPrevious={() => actions?.previous()}
      onNext={() => actions?.next()}
    />
  );
}

function SessionTimers({ manifest, chapter }: Props) {
  const useSession = useChapterSessionOf(manifest.id, chapter.id);
  const actions = useSession((v) => v.actions, null);
  const sleep = useSession((v) => v.sleep, null);
  const secondsLeft = useSession((v) => v.secondsLeft, 0);
  const stoppedBy = useSession((v) => v.stoppedBy, null);
  return <TimerControls sleep={sleep} secondsLeft={secondsLeft} stoppedBy={stoppedBy} onChange={(choice) => actions?.startSleep(choice)} />;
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
    () => openListening({ manifest, chapter, arrived }),
    // The session is asked for on arriving; this page is one per Chapter.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    []
  );

  useEffect(() => {
    localStorage.setItem(LAST_KEY, JSON.stringify({ bookId: manifest.id, chapterId: chapter.id, title: manifest.title }));
  }, [manifest.id, manifest.title, chapter.id]);

  const useSession = useChapterSessionOf(manifest.id, chapter.id);
  const actions = useSession((v) => v.actions, null);
  const failed = useSession((v) => v.error !== '', false);
  const failure = useSession((v) => v.failure, null);
  const offer = useSession((v) => (v.playing ? null : v.offer), null);
  const conflict = useSession((v) => v.conflict, null);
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

      {failed ? <PlaybackError failure={failure} className="text-sm" /> : null}

      <SessionPlayer manifest={manifest} chapter={chapter} />

      {offer ? (
        <ResumeBanner manifest={manifest} offer={offer} onResume={(place) => actions?.resume(place)} onDismiss={() => actions?.dismissOffer()} />
      ) : null}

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

      <SessionTimers manifest={manifest} chapter={chapter} />

      {lookup ? <DictionaryPanel lang={manifest.language} request={lookup} onClose={() => setLookup(null)} /> : null}

      {conflict ? (
        <ConflictDialog manifest={manifest} current={conflict} onJump={() => actions?.jumpThere()} onKeep={() => actions?.keepMine()} />
      ) : null}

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
          {!following && activeId ? (
            <button
              type="button"
              onClick={() => setFollowing(true)}
              className="fixed bottom-24 right-4 min-h-11 rounded-full bg-accent px-4 text-sm font-semibold text-on-primary shadow-lg"
            >
              <Trans>Jump to current</Trans>
            </button>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}

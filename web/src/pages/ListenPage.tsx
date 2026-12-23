import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import { fileUrl, libraryApi, type ChapterRef, type PublishedManifest } from '../api/library';
import type { Place } from '../api/progress';
import { PlaybackError } from '../components/PlaybackError';
import { PlayerControls } from '../components/PlayerControls';
import { ConflictDialog, ResumeBanner } from '../components/ProgressPrompts';
import { TimerControls } from '../components/TimerControls';
import { DictionaryPanel } from '../components/DictionaryPanel';
import { Reader } from '../components/Reader';
import { useAsync } from '../hooks/useAsync';
import { useChapterContent } from '../hooks/useChapterContent';
import { usePlaybackTimers } from '../hooks/usePlaybackTimers';
import { useProgress } from '../hooks/useProgress';
import { usePlayer } from '../hooks/usePlayer';
import { useReaderSettings } from '../hooks/useReaderSettings';
import { bindMediaSession, setPlaybackState, updatePosition } from '../lib/mediaSession';
import { activeSentence } from '../lib/playback';
import { resolvePlace } from '../lib/progress';
import { listeningAudio } from '../lib/listeningAudio';
import { FADE_MS } from '../lib/timers';

const LAST_KEY = 'audiobook.last';

/** Reader and player for one Chapter. */
export function ListenPage() {
  const { id = '', cid = '' } = useParams();
  const manifest = useAsync(() => libraryApi.manifest(id), `manifest:${id}`);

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
  // One instance per Chapter, so nothing of the previous Chapter (audio, text, timings) can leak in.
  return <Listening key={chapter.id} manifest={manifest.data} chapter={chapter} />;
}

function Listening({ manifest, chapter }: { manifest: PublishedManifest; chapter: ChapterRef }) {
  const { t } = useLingui();
  const navigate = useNavigate();
  const [settings] = useReaderSettings();
  const content = useChapterContent(manifest.id, chapter);
  const [following, setFollowing] = useState(true);

  const index = manifest.chapters.findIndex((c) => c.id === chapter.id);
  const previous = manifest.chapters[index - 1];
  const next = manifest.chapters[index + 1];
  // State travels with in-player navigation: keep playing, or go to a chosen place.
  // Read once and then removed from the history entry, so a reload does not repeat it.
  const location = useLocation();
  const [arrived] = useState(() => (location.state as { place?: Place; play?: boolean } | null) ?? null);
  useEffect(() => {
    if (arrived) navigate(location.pathname, { replace: true, state: null });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const go = (c: ChapterRef, keepPlaying = false) => {
    navigate(`/books/${manifest.id}/chapters/${c.id}`, { replace: true, state: { play: keepPlaying || playingRef.current } });
  };
  const playingRef = useRef(false);

  const chapterEnd = useRef<() => void>(() => {});
  const player = usePlayer({
    bookId: manifest.id,
    chapter,
    autoplay: Boolean(arrived?.play && !arrived.place),
    onChapterEnd: () => chapterEnd.current(),
    element: listeningAudio,
    // Load the Part of a chosen place at once; the Sentences refine the spot when the text is there.
    startAt: arrived?.place?.chapterId === chapter.id ? resolvePlace(arrived.place, chapter, []) : undefined,
  });

  useEffect(() => {
    localStorage.setItem(LAST_KEY, JSON.stringify({ bookId: manifest.id, chapterId: chapter.id, title: manifest.title }));
  }, [manifest.id, manifest.title, chapter.id]);

  const sentences = useMemo(() => (content.status === 'ready' ? content.data.sentences : []), [content]);
  const activeIdx = activeSentence(sentences, player.time);
  const activeId = activeIdx >= 0 ? sentences[activeIdx].id : null;

  useEffect(() => {
    playingRef.current = player.playing;
  });
  const [lookingUp, setLookingUp] = useState(false);
  const [lookup, setLookup] = useState<{ word: string; n: number } | null>(null);
  const askWord = useCallback((word: string) => setLookup((l) => ({ word, n: (l?.n ?? 0) + 1 })), []);
  const progress = useProgress({ manifest, chapter, sentences, time: player.time, playing: player.playing, pause: player.pause, offerResume: arrived === null });
  const timers = usePlaybackTimers({
    playing: player.playing,
    stop: () => player.fadeOutAndPause(FADE_MS),
  });
  useEffect(() => {
    chapterEnd.current = () => {
      // A timer that is fading audio out, or set for the end of the Chapter, keeps the Listener here.
      if (timers.isStopping() || timers.chapterEnded()) return;
      if (next) go(next, true);
    };
  });

  // Something the Listener does: remember it as the place they last touched.
  const seekTo = (chapterTime: number, startPlaying = false) => {
    setFollowing(true);
    player.seek(chapterTime, startPlaying);
    progress.interact(chapterTime);
  };
  const togglePlay = () => {
    if (player.playing) player.pause();
    else player.play();
    progress.interact();
  };
  const skipBy = (delta: number) => {
    player.skip(delta);
    progress.interact(Math.max(0, player.time + delta));
  };

  // Arriving from the previous or next Chapter is something the Listener did: remember the start of this one.
  // A chosen place is saved when it is applied below.
  useEffect(() => {
    if (arrived && !arrived.place) progress.interact(0);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // A place chosen on another Chapter (resume, or "jump there"): apply it once this Chapter is ready.
  const wanted = arrived;
  const applied = useRef<Place | null>(null);
  useEffect(() => {
    const place = wanted?.place;
    if (!place || place.chapterId !== chapter.id || content.status !== 'ready' || player.loading || applied.current === place) return;
    applied.current = place;
    seekTo(resolvePlace(place, chapter, sentences), Boolean(wanted?.play));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [wanted?.place, chapter.id, content.status, player.loading]);

  const goToPlace = (place: Place, startPlaying: boolean) => {
    if (place.chapterId === chapter.id) {
      seekTo(resolvePlace(place, chapter, sentences), startPlaying);
    } else {
      if (startPlaying) player.unlock();
      navigate(`/books/${manifest.id}/chapters/${place.chapterId}`, { replace: true, state: { place, play: startPlaying } });
    }
  };

  useEffect(() => {
    if (!following || !activeId) return;
    document.getElementById(`s-${activeId}`)?.scrollIntoView?.({ block: 'center', behavior: 'smooth' });
  }, [activeId, following]);

  const { play, pause, skip, seek } = player;
  useEffect(
    () =>
      bindMediaSession(
        {
          title: chapter.title,
          artist: manifest.author,
          album: manifest.title,
          artwork: manifest.cover ? fileUrl(manifest.id, manifest.cover) : undefined,
        },
        {
          play: () => {
            play();
            progress.interact();
          },
          pause: () => {
            pause();
            progress.interact();
          },
          seekBackward: () => skipBy(-15),
          seekForward: () => skipBy(30),
          previous: previous ? () => go(previous) : undefined,
          next: next ? () => go(next) : undefined,
          seekTo: (t) => seekTo(t),
        }
      ),
    // The handlers are recreated on every render and only reach the latest state through the player; the
    // session is rebound when the Chapter or the player functions change.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [chapter.id, manifest.id, play, pause, skip, seek, previous?.id, next?.id]
  );
  useEffect(() => setPlaybackState(player.playing), [player.playing]);
  useEffect(() => updatePosition(player.duration, player.time, player.speed), [player.duration, player.time, player.speed]);

  function seekToSentence(sentenceId: string) {
    const s = sentences.find((x) => x.id === sentenceId);
    if (!s) return;
    seekTo(s.start, true);
  }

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

      {player.error ? (
        <PlaybackError failure={player.failure} className="text-sm" />
      ) : null}

      <PlayerControls
        playing={player.playing}
        loading={player.loading}
        time={player.time}
        duration={player.duration}
        speed={player.speed}
        hasPrevious={Boolean(previous)}
        hasNext={Boolean(next)}
        onToggle={togglePlay}
        onSeek={(t) => seekTo(t)}
        onSkip={skipBy}
        onSpeed={player.setSpeed}
        onPrevious={() => previous && go(previous)}
        onNext={() => next && go(next)}
      />

      {progress.offer && !player.playing ? (
        <ResumeBanner
          manifest={manifest}
          offer={progress.offer}
          onResume={(place) => {
            progress.dismissOffer();
            goToPlace(place, true);
          }}
          onDismiss={progress.dismissOffer}
        />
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

      <TimerControls sleep={timers.sleep} secondsLeft={timers.secondsLeft} stoppedBy={timers.stoppedBy} onChange={timers.startSleep} />

      {lookup ? <DictionaryPanel lang={manifest.language} request={lookup} onClose={() => setLookup(null)} /> : null}

      {progress.conflict ? (
        <ConflictDialog
          manifest={manifest}
          current={progress.conflict}
          onJump={() => {
            const place = progress.acceptOther();
            if (place) goToPlace(place, false);
          }}
          onKeep={progress.keepMine}
        />
      ) : null}

      {content.status === 'loading' ? (
        <p role="status" className="text-on-surface-variant">
          <Trans>Loading the text…</Trans>
        </p>
      ) : null}
      {content.status === 'error' ? (
        <p role="alert" className="text-sm text-error">
          {content.message}
        </p>
      ) : null}
      {content.status === 'ready' ? (
        <div
          onWheel={() => setFollowing(false)}
          onTouchMove={() => setFollowing(false)}
          className="relative"
          aria-label={t`Chapter text`}
        >
          <Reader
            text={content.data.text}
            activeId={activeId}
            settings={settings}
            onSeek={seekToSentence}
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

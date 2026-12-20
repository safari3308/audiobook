import { useEffect, useMemo, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import { fileUrl, libraryApi, type ChapterRef, type PublishedManifest } from '../api/library';
import { PlayerControls } from '../components/PlayerControls';
import { Reader } from '../components/Reader';
import { useAsync } from '../hooks/useAsync';
import { useChapterContent } from '../hooks/useChapterContent';
import { usePlayer } from '../hooks/usePlayer';
import { useReaderSettings } from '../hooks/useReaderSettings';
import { bindMediaSession, setPlaybackState, updatePosition } from '../lib/mediaSession';
import { activeSentence } from '../lib/playback';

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
      <p role="alert" className="text-error">
        <Trans>This chapter is not in the book.</Trans>
      </p>
    );
  }
  return <Listening manifest={manifest.data} chapter={chapter} />;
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
  const go = (c: ChapterRef) => {
    setFollowing(true);
    navigate(`/books/${manifest.id}/chapters/${c.id}`, { replace: true });
  };

  const player = usePlayer({
    bookId: manifest.id,
    chapter,
    autoplay: false,
    onChapterEnd: () => {
      if (next) go(next);
    },
  });

  useEffect(() => {
    localStorage.setItem(LAST_KEY, JSON.stringify({ bookId: manifest.id, chapterId: chapter.id, title: manifest.title }));
  }, [manifest.id, manifest.title, chapter.id]);

  const sentences = useMemo(() => (content.status === 'ready' ? content.data.sentences : []), [content]);
  const activeIdx = activeSentence(sentences, player.time);
  const activeId = activeIdx >= 0 ? sentences[activeIdx].id : null;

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
          play,
          pause,
          seekBackward: () => skip(-15),
          seekForward: () => skip(30),
          previous: previous ? () => go(previous) : undefined,
          next: next ? () => go(next) : undefined,
          seekTo: seek,
        }
      ),
    // go() only navigates; it is recreated on every render and must not rebind the session.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [chapter.id, manifest.id, play, pause, skip, seek, previous?.id, next?.id]
  );
  useEffect(() => setPlaybackState(player.playing), [player.playing]);
  useEffect(() => updatePosition(player.duration, player.time, player.speed), [player.duration, player.time, player.speed]);

  function seekToSentence(sentenceId: string) {
    const s = sentences.find((x) => x.id === sentenceId);
    if (!s) return;
    setFollowing(true);
    player.seek(s.start);
    player.play();
  }

  return (
    <div className="grid gap-4">
      <div className="flex items-center justify-between gap-3">
        <Link to={`/books/${manifest.id}`} className="text-sm text-primary">
          <Trans>← Chapters</Trans>
        </Link>
        <span className="truncate text-sm text-on-surface-variant">{manifest.title}</span>
      </div>
      <h2 className="text-xl font-semibold leading-tight">{chapter.title}</h2>

      {player.error ? (
        <p role="alert" className="text-sm text-error">
          {player.error}
        </p>
      ) : null}

      <PlayerControls
        playing={player.playing}
        loading={player.loading}
        time={player.time}
        duration={player.duration || chapter.durationSeconds}
        speed={player.speed}
        hasPrevious={Boolean(previous)}
        hasNext={Boolean(next)}
        onToggle={player.playing ? player.pause : player.play}
        onSeek={player.seek}
        onSkip={player.skip}
        onSpeed={player.setSpeed}
        onPrevious={() => previous && go(previous)}
        onNext={() => next && go(next)}
      />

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
          <Reader text={content.data.text} activeId={activeId} settings={settings} onSeek={seekToSentence} />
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

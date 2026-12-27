import { useCallback, useEffect, useMemo, useRef } from 'react';
import { Link, useNavigate, useOutletContext, useParams } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import type { ChapterRef } from '../api/library';
import { narrationApi } from '../api/narration';
import { NoAudioLabel } from '../components/NoAudioLabel';
import { PlaybackError } from '../components/PlaybackError';
import { PlayerControls } from '../components/PlayerControls';
import { Reader } from '../components/Reader';
import { SelectionMenu } from '../components/SelectionMenu';
import type { WorkspaceContext } from '../components/workspaceContext';
import { useBook, useChapter } from '../hooks/useBooks';
import { useChapterPreview } from '../hooks/useChapterPreview';
import { useOnRevision } from '../hooks/useOnRevision';
import { usePlayer } from '../hooks/usePlayer';
import { useReaderSettings } from '../hooks/useReaderSettings';
import { useTextSelection } from '../hooks/useTextSelection';
import { useTouchClicks } from '../hooks/useTouchClicks';
import { choiceOf } from '../lib/chapterChoice';
import { activeSentence } from '../lib/playback';

/** The nearest Chapters before and after one that `has` accepts. */
function neighbours<T extends { id: string }>(chapters: T[], id: string, has: (c: T) => boolean) {
  const at = chapters.findIndex((c) => c.id === id);
  if (at < 0) return { previous: undefined, next: undefined };
  return { previous: chapters.slice(0, at).reverse().find(has), next: chapters.slice(at + 1).find(has) };
}

/** Keyed by chapter so moving between Chapters never carries the previous Chapter's player along. */
export function PreviewPage() {
  const { id = '', cid = '' } = useParams();
  return <Preview key={`${id}/${cid}`} id={id} cid={cid} />;
}

/**
 * Read-only Preview of a Chapter the way a Listener meets it: the reader text, the narrated audio and the
 * highlighted Sentence. It uses the Listener's reader and player, writes no Progress and changes nothing.
 */
function Preview({ id, cid }: { id: string; cid: string }) {
  const { t } = useLingui();
  const navigate = useNavigate();
  const book = useBook(id);
  const chapter = useChapter(id, cid);
  const info = useChapterPreview(id, cid, book.status === 'ready' ? book.data.updatedAt : '');
  const [settings] = useReaderSettings();
  // The page stays behind the commands of the Book, some of which change this Chapter's text.
  const workspace = useOutletContext<WorkspaceContext | undefined>();
  const { reload: reloadText } = chapter;
  const { reload: reloadAudio } = info;
  useOnRevision(
    workspace?.revision ?? 0,
    useCallback(() => {
      reloadText();
      reloadAudio();
    }, [reloadText, reloadAudio])
  );

  // useAsync hands back a new object on every render; the player must only restart when the data does.
  const infoData = info.status === 'ready' ? info.data : null;
  // The sidebar's Chapters follow a changed choice; this page's own answers are only what there is without it.
  const chapters = workspace?.chapters ?? (book.status === 'ready' ? book.data.chapters : []);
  const own = workspace?.chapters.find((c) => c.id === cid) ?? (chapter.status === 'ready' ? chapter.data : undefined);
  const choice = own && choiceOf(own);
  // Only a Chapter to narrate has a player, and only with audio of its text: nothing else is published. A choice
  // not known yet counts as not.
  const silent = choice !== 'narrate' || Boolean(infoData?.textChanged);
  const ref = useMemo<ChapterRef | undefined>(() => {
    if (!infoData || infoData.parts.length === 0 || silent) return undefined;
    return {
      id: cid,
      title: '',
      durationSeconds: infoData.durationSeconds,
      parts: infoData.parts.map((p) => ({ index: p.index, audio: '', timing: '', durationSeconds: p.durationSeconds, size: 0, firstSentence: '', lastSentence: '' })),
    };
  }, [infoData, cid, silent]);
  const audioUrl = useCallback((part: number) => narrationApi.audioUrl(id, cid, part, infoData?.audioVersion), [id, cid, infoData?.audioVersion]);
  const player = usePlayer({ bookId: id, chapter: ref, autoplay: false, onChapterEnd: () => {}, audioUrl });
  // A Chapter that stops being narrated while it plays must not start again by itself when it is narrated once more.
  const { pause } = player;
  useEffect(() => {
    if (silent) pause();
  }, [silent, pause]);

  const sentences = useMemo(() => infoData?.sentences ?? [], [infoData]);
  const activeIdx = ref ? activeSentence(sentences, player.time) : -1; // without a player nothing is being read
  const activeId = activeIdx >= 0 ? sentences[activeIdx].id : null;
  const textRef = useRef<HTMLDivElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const scrollerRef = useRef<HTMLDivElement>(null);
  const touchClicks = useTouchClicks();
  const { selected, changing, keyboardChoice, choose, drop } = useTextSelection({ text: textRef, menu: menuRef, scroller: scrollerRef });
  const selecting = selected !== null;
  useEffect(() => {
    if (activeId && player.playing && !selecting) document.getElementById(`s-${activeId}`)?.scrollIntoView?.({ block: 'center', behavior: 'smooth' });
  }, [activeId, player.playing, selecting]);

  if (chapter.status === 'loading' || book.status === 'loading' || info.status === 'loading') {
    return (
      <p role="status" className="p-6 text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }
  const failed = chapter.status === 'error' ? chapter.message : book.status === 'error' ? book.message : info.status === 'error' ? info.message : '';
  if (chapter.status !== 'ready' || book.status !== 'ready' || info.status !== 'ready') {
    return (
      <p role="alert" className="p-6 text-error">
        {failed}
      </p>
    );
  }

  // As on Hosting: the Chapter links go through what is published, the player past Text only Chapters.
  const links = neighbours(chapters, cid, (c) => choiceOf(c) !== 'leaveOut');
  const played = neighbours(chapters, cid, (c) => choiceOf(c) === 'narrate');
  const go = (to: { id: string }) => navigate(`/books/${id}/preview/${to.id}`);
  const hasAudio = Boolean(ref);

  function seekToSentence(sentenceId: string) {
    const s = sentences.find((x) => x.id === sentenceId);
    if (s) player.seek(s.start, true);
  }

  return (
    <div className="flex h-full flex-col">
      <header className="flex items-center gap-3 border-b border-surface-high px-6 py-3">
        <h3 className="truncate text-lg font-semibold">{chapter.data.title}</h3>
        <span className="rounded-md bg-surface-high px-2 py-0.5 text-xs text-on-surface-variant">
          <Trans>Preview</Trans>
        </span>
        <nav aria-label={t`Chapters`} className="ml-auto flex items-center gap-3 text-sm">
          {links.previous ? (
            <Link to={`/books/${id}/preview/${links.previous.id}`} title={links.previous.title} className="text-primary">
              <Trans>← Previous chapter</Trans>
            </Link>
          ) : null}
          {links.next ? (
            <Link to={`/books/${id}/preview/${links.next.id}`} title={links.next.title} className="text-primary">
              <Trans>Next chapter →</Trans>
            </Link>
          ) : null}
        </nav>
        <Link to={`/books/${id}/chapters/${cid}`} className="text-sm text-primary">
          <Trans>Edit</Trans>
        </Link>
      </header>
      <div className="relative flex min-h-0 flex-1 flex-col">
      <div ref={scrollerRef} className="min-h-0 flex-1 overflow-y-auto p-6">
        {choice !== 'narrate' ? (
          <p role="status" className="mb-4 rounded-lg bg-surface-low p-3 text-sm text-on-surface-variant">
            {choice === 'text' ? <NoAudioLabel noAudio="never" /> : <Trans>Leave out: this chapter is not published.</Trans>}
          </p>
        ) : info.data.textChanged || !ref ? (
          <p role="status" className="mb-4 rounded-lg bg-surface-low p-3 text-sm text-on-surface-variant">
            <span className="font-semibold text-on-surface">
              <NoAudioLabel noAudio="later" />
            </span>{' '}
            <span>
              {info.data.textChanged ? (
                <Trans>The text changed after this audio was made, so the audio is not published.</Trans>
              ) : (
                <Trans>This chapter has no audio yet.</Trans>
              )}
            </span>
          </p>
        ) : info.data.state === 'stale' ? (
          <p role="status" className="mb-4 rounded-lg bg-surface-low p-3 text-sm text-on-surface-variant">
            <Trans>This audio was made with an earlier voice or speed. It is published as it is.</Trans>
          </p>
        ) : null}
        {/* The room below lets the last lines be scrolled above the menu. */}
        <div ref={textRef} className="pb-16">
          <Reader text={chapter.data} activeId={activeId} settings={settings} onChoose={hasAudio ? choose : undefined} />
        </div>
      </div>
      {selected && hasAudio ? (
        <SelectionMenu
          menu={menuRef}
          entries={[
            {
              id: 'listen',
              label: <Trans>Listen from here</Trans>,
              onChoose: () => {
                seekToSentence(selected.sentenceId);
                drop();
              },
            },
          ]}
          hidden={changing}
          focus={keyboardChoice}
          className="pointer-events-none absolute inset-x-0 bottom-0 mx-auto max-w-xs"
        />
      ) : null}
      </div>
      {hasAudio ? (
        <div ref={touchClicks} data-over-text className="border-t border-surface-high p-4">
          {player.error ? (
            <PlaybackError failure={player.failure} className="mb-2 text-sm" />
          ) : null}
          <PlayerControls
            playing={player.playing}
            loading={player.loading}
            time={player.time}
            duration={player.duration}
            speed={player.speed}
            hasPrevious={Boolean(played.previous)}
            hasNext={Boolean(played.next)}
            onToggle={() => (player.playing ? player.pause() : player.play())}
            onSeek={(t) => player.seek(t)}
            onSkip={player.skip}
            onSpeed={player.setSpeed}
            onPrevious={() => played.previous && go(played.previous)}
            onNext={() => played.next && go(played.next)}
          />
        </div>
      ) : null}
    </div>
  );
}

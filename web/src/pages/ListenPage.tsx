import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Link, Navigate, useLocation, useNavigate, useNavigationType, useParams } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import type { Bookmark } from '../api/bookmarks';
import { libraryApi, type ChapterRef, type PublishedManifest } from '../api/library';
import { Bookmarks } from '../components/Bookmarks';
import { DictionaryPanel } from '../components/DictionaryPanel';
import { Reader } from '../components/Reader';
import { SelectionMenu, type SelectionEntry } from '../components/SelectionMenu';
import { useAsync } from '../hooks/useAsync';
import { useBookmarks } from '../hooks/useBookmarks';
import { useListenFromBookmark } from '../hooks/useListenFromBookmark';
import { useChapterSessionOf, useListening } from '../hooks/useListeningSession';
import { useReaderSettings } from '../hooks/useReaderSettings';
import { useStatus } from '../hooks/useStatus';
import { useTextSelection } from '../hooks/useTextSelection';
import { sentenceFinder, sentenceIds } from '../lib/bookmarkPlace';
import { bookmarkId, MAX_PER_BOOK } from '../lib/bookmarks';
import { takesLookup } from '../lib/lookupWord';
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

  const [lookup, setLookup] = useState<{ word: string; n: number } | null>(null);
  const textRef = useRef<HTMLDivElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const { selected, changing, keyboardChoice, choose, drop } = useTextSelection({ text: textRef, menu: menuRef, confine: true });
  const selecting = selected !== null;
  // The panel stands over the text, where a new selection and its handles need the room.
  if (selecting && lookup) setLookup(null);

  const { bookmarks, add, remove, refused } = useBookmarks(manifest.id);
  const listenFrom = useListenFromBookmark(manifest);
  const [status, say] = useStatus();
  const full = t`This book has ${MAX_PER_BOOK} bookmarks. Remove one to add another.`;
  useEffect(() => {
    if (refused) say(full);
  }, [refused, say, full]);
  // Where each Bookmark of this Chapter stands in the text as it is now.
  const find = useMemo(() => (content ? sentenceFinder(sentenceIds(content.text)) : null), [content]);
  const here = useMemo(
    () => (find ? bookmarks.filter((b) => b.chapterId === chapter.id).map((b) => ({ b, at: find(b) })) : []),
    [bookmarks, find, chapter.id]
  );
  const marked = useMemo(() => new Set(here.flatMap((m) => m.at ?? [])), [here]);

  // A Sentence to look at, until the text is there to show it.
  const [target, setTarget] = useState(arrived?.show ?? null);
  useEffect(() => {
    if (!target || !find) return;
    const at = find(target);
    const sentence = at ? document.getElementById(`s-${at}`) : null;
    sentence?.scrollIntoView?.({ block: 'center' });
    sentence?.focus({ preventScroll: true });
    setTarget(null);
  }, [target, find]);
  const openBookmark = ({ chapterId, sentenceId, sentenceIndex }: Bookmark) => {
    const show = { sentenceId, sentenceIndex };
    if (chapterId !== chapter.id) {
      navigate(`/books/${manifest.id}/chapters/${chapterId}`, { state: { show } });
      return;
    }
    // In this Chapter it only scrolls; the audio goes on.
    setFollowing(false);
    setTarget(show);
  };

  // Following waits while text is selected, and is afterwards what it was before.
  useEffect(() => {
    if (!following || !activeId || selecting) return;
    document.getElementById(`s-${activeId}`)?.scrollIntoView?.({ block: 'center', behavior: 'smooth' });
  }, [activeId, following, selecting]);
  // Scrolling with a selection, as when a handle is dragged, is not scrolling away from the audio.
  const scrolledAway = () => {
    if (!selecting) setFollowing(false);
  };

  const entries: SelectionEntry[] = [];
  if (selected) {
    const { sentenceId, sentenceIndex, start, text } = selected;
    const key = { chapterId: chapter.id, sentenceId, start, text };
    // Exactly this selection, also when its Sentence has moved since it was marked.
    const kept =
      here.find((m) => bookmarkId(m.b) === bookmarkId(key))?.b ?? here.find((m) => m.at === sentenceId && m.b.start === start && m.b.text === text)?.b;
    if (takesLookup(manifest.language, selected.text)) {
      entries.push({
        id: 'lookup',
        label: <Trans>Look up</Trans>,
        onChoose: () => {
          setLookup((l) => ({ word: selected.text, n: (l?.n ?? 0) + 1 }));
          drop();
        },
      });
    }
    if (chapter.parts.length > 0) {
      entries.push({
        id: 'listen',
        label: <Trans>Listen from here</Trans>,
        // In the tap itself: iOS lets audio start only then.
        onChoose: () => {
          actions?.seekToSentence(selected.sentenceId);
          drop();
        },
      });
    }
    entries.push({
      id: 'bookmark',
      label: kept ? <Trans>Remove bookmark</Trans> : <Trans>Bookmark</Trans>,
      onChoose: () => {
        if (kept) {
          say(remove(kept) === 'kept' ? t`Bookmark removed` : t`The bookmark could not be changed on this device.`);
        } else {
          const result = add({ ...key, sentenceIndex, createdAt: new Date().toISOString() });
          say(result === 'kept' ? t`Bookmarked` : result === 'full' ? full : t`The bookmark could not be changed on this device.`);
        }
        drop();
      },
    });
  }

  return (
    // The column may be narrower than its longest line, so a long title is cut instead of widening the page.
    <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
      <div className="flex items-center justify-between gap-3">
        <Link to={`/books/${manifest.id}`} className="shrink-0 whitespace-nowrap text-sm text-primary">
          <Trans>← Chapters</Trans>
        </Link>
        <span className="min-w-0 flex-1 truncate text-right text-sm text-on-surface-variant">{manifest.title}</span>
        <Bookmarks manifest={manifest} bookmarks={bookmarks} compact onAdd={add} onRemove={remove} onOpen={openBookmark} onListen={listenFrom} />
      </div>
      <h2 className="text-xl font-semibold leading-tight">{chapter.title}</h2>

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
        // The room below lets the last lines be scrolled above the menu.
        <div ref={textRef} onWheel={scrolledAway} onTouchMove={scrolledAway} className="relative pb-24" aria-label={t`Chapter text`}>
          <Reader text={content.text} activeId={activeId} settings={settings} marked={marked} onChoose={choose} />
        </div>
      ) : null}

      {/* Always there, so that a screen reader hears what is put in it. It holds nothing to press. */}
      <div aria-live="polite" className="pointer-events-none fixed inset-x-0 bottom-(--bottom-visible,0px) z-20 flex justify-center px-4 pb-2">
        {status ? <p className="rounded-full bg-surface-highest px-4 py-2 text-sm shadow-lg">{status}</p> : null}
      </div>

      {entries.length > 0 ? (
        <SelectionMenu
          menu={menuRef}
          entries={entries}
          hidden={changing}
          focus={keyboardChoice}
          className="pointer-events-none fixed inset-x-0 bottom-(--bottom-visible,0px) z-20 mx-auto max-w-md"
        />
      ) : null}
    </div>
  );
}

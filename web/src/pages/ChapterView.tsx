import { useEffect, useMemo, useRef, useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import type { Bookmark } from '../api/bookmarks';
import type { ChapterRef, ChapterText, PublishedManifest } from '../api/library';
import { Bookmarks } from '../components/Bookmarks';
import { DictionaryPanel } from '../components/DictionaryPanel';
import { Reader } from '../components/Reader';
import { SelectionMenu, type SelectionEntry } from '../components/SelectionMenu';
import { useBookmarks } from '../hooks/useBookmarks';
import { useListenFromBookmark } from '../hooks/useListenFromBookmark';
import { useReaderSettings } from '../hooks/useReaderSettings';
import { useTextSelection } from '../hooks/useTextSelection';
import { sentenceFinder, sentenceIds } from '../lib/bookmarkPlace';
import { bookmarkId } from '../lib/bookmarks';
import { takesLookup } from '../lib/lookupWord';
import { setFollowing, type Arrival } from '../lib/listeningSession';

interface Props {
  manifest: PublishedManifest;
  chapter: ChapterRef;
  status: 'loading' | 'ready' | 'error';
  text: ChapterText | null;
  error: string;
  /** A Sentence to look at when the text is there. */
  show: Arrival['show'] | null;
  /** The Sentence that is sounding, and whether the page keeps it in view. */
  activeId?: string | null;
  following?: boolean;
  /** Absent where there is no audio. */
  onListenFrom?: (sentenceId: string) => void;
  /** Said under the title. */
  note?: React.ReactNode;
  /** Next Book in the same Series, shown at the end of the final Chapter. */
  nextBook?: { id: string; title: string } | null;
}

/** A Chapter to read: its text, the selection menu, the lookup and the Bookmarks. */
export function ChapterView({ manifest, chapter, status: textStatus, text, error, show, activeId = null, following = false, onListenFrom, note, nextBook = null }: Props) {
  const { t } = useLingui();
  const navigate = useNavigate();
  const [settings] = useReaderSettings();

  const [lookup, setLookup] = useState<{ word: string; n: number } | null>(null);
  const textRef = useRef<HTMLDivElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const { selected, changing, keyboardChoice, choose, drop } = useTextSelection({ text: textRef, menu: menuRef, confine: true });
  const selecting = selected !== null;
  // The panel stands over the text, where a new selection and its handles need the room.
  if (selecting && lookup) setLookup(null);

  const { bookmarks, add, remove, status, problem } = useBookmarks(manifest.id);
  const listenFrom = useListenFromBookmark(manifest);
  // Where each Bookmark of this Chapter stands in the text as it is now.
  const find = useMemo(() => (text ? sentenceFinder(sentenceIds(text)) : null), [text]);
  const here = useMemo(
    () => (find ? bookmarks.filter((b) => b.chapterId === chapter.id).map((b) => ({ b, at: find(b) })) : []),
    [bookmarks, find, chapter.id]
  );
  const marked = useMemo(() => new Set(here.flatMap((m) => m.at ?? [])), [here]);

  // A Sentence to look at, until the text is there to show it.
  const [target, setTarget] = useState(show);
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
    if (following) setFollowing(false);
    setTarget(show);
  };

  // Following waits while text is selected, and is afterwards what it was before.
  useEffect(() => {
    if (!following || !activeId || selecting) return;
    document.getElementById(`s-${activeId}`)?.scrollIntoView?.({ block: 'center', behavior: 'smooth' });
  }, [activeId, following, selecting]);
  // Scrolling with a selection, as when a handle is dragged, is not scrolling away from the audio.
  const scrolledAway = () => {
    if (following && !selecting) setFollowing(false);
  };

  const entries: SelectionEntry[] = [];
  if (selected) {
    const { sentenceId, sentenceIndex, start, text: words } = selected;
    const key = { chapterId: chapter.id, sentenceId, start, text: words };
    // Exactly this selection, also when its Sentence has moved since it was marked.
    const kept =
      here.find((m) => bookmarkId(m.b) === bookmarkId(key))?.b ?? here.find((m) => m.at === sentenceId && m.b.start === start && m.b.text === words)?.b;
    if (takesLookup(manifest.language, words)) {
      entries.push({
        id: 'lookup',
        label: <Trans>Look up</Trans>,
        onChoose: () => {
          setLookup((l) => ({ word: words, n: (l?.n ?? 0) + 1 }));
          drop();
        },
      });
    }
    if (onListenFrom) {
      entries.push({
        id: 'listen',
        label: <Trans>Listen from here</Trans>,
        // In the tap itself: iOS lets audio start only then.
        onChoose: () => {
          onListenFrom(sentenceId);
          drop();
        },
      });
    }
    entries.push({
      id: 'bookmark',
      label: kept ? <Trans>Remove bookmark</Trans> : <Trans>Bookmark</Trans>,
      onChoose: () => {
        if (kept) remove(kept);
        else add({ ...key, sentenceIndex, createdAt: new Date().toISOString() });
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
        <Bookmarks manifest={manifest} bookmarks={bookmarks} compact status={status} problem={problem} quiet={entries.length > 0} onAdd={add} onRemove={remove} onOpen={openBookmark} onListen={listenFrom} />
      </div>
      <h2 className="text-xl font-semibold leading-tight">{chapter.title}</h2>
      {note}

      {lookup ? <DictionaryPanel lang={manifest.language} request={lookup} onClose={() => setLookup(null)} /> : null}

      {textStatus === 'loading' ? (
        <p role="status" className="text-on-surface-variant">
          <Trans>Loading the text…</Trans>
        </p>
      ) : null}
      {textStatus === 'error' ? (
        <p role="alert" className="text-sm text-error">
          {error}
        </p>
      ) : null}
      {text ? (
        // The room below lets the last lines be scrolled above the menu.
        <div ref={textRef} onWheel={scrolledAway} onTouchMove={scrolledAway} className={`relative ${nextBook ? 'pb-6' : 'pb-24'}`} aria-label={t`Chapter text`}>
          <Reader text={text} activeId={activeId} settings={settings} marked={marked} onChoose={choose} />
        </div>
      ) : null}

      {text && nextBook ? (
        <div className="pb-24">
          <Link
            to={`/books/${nextBook.id}`}
            className="grid gap-1 rounded-2xl bg-surface-low p-4"
          >
            <span className="text-xs text-on-surface-variant">
              <Trans>Next book in series</Trans>
            </span>
            <span className="font-semibold text-primary">{nextBook.title}</span>
          </Link>
        </div>
      ) : null}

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

import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Link, Navigate, useLocation, useNavigate, useNavigationType, useParams } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import { libraryApi, type ChapterRef, type PublishedManifest } from '../api/library';
import { DictionaryPanel } from '../components/DictionaryPanel';
import { Reader } from '../components/Reader';
import { SelectionMenu, type SelectionEntry } from '../components/SelectionMenu';
import { useAsync } from '../hooks/useAsync';
import { useChapterSessionOf, useListening } from '../hooks/useListeningSession';
import { useReaderSettings } from '../hooks/useReaderSettings';
import { useTextSelection } from '../hooks/useTextSelection';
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

  const [lookup, setLookup] = useState<{ word: string; n: number } | null>(null);
  const textRef = useRef<HTMLDivElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const { selected, changing, keyboardChoice, choose, drop } = useTextSelection({ text: textRef, menu: menuRef, confine: true });
  const selecting = selected !== null;
  // The panel stands over the text, where a new selection and its handles need the room.
  if (selecting && lookup) setLookup(null);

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
          <Reader text={content.text} activeId={activeId} settings={settings} onChoose={choose} />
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

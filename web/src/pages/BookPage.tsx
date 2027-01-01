import { useChoiceActions } from '../hooks/useChoiceActions';
import { choiceOf, type ChapterChoice } from '../lib/chapterChoice';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Link, Outlet, useNavigate, useOutlet, useParams } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import { booksApi, type ChapterStat, type MetadataInput } from '../api/books';
import type { SpellIssue } from '../api/spellcheck';
import { consoleApi, type ConsoleEntry } from '../api/console';
import { narrationApi } from '../api/narration';
import { BookActionBar } from '../components/BookActionBar';
import { BookDrawer } from '../components/BookDrawer';
import { BookMetadataForm } from '../components/BookMetadataForm';
import { BottomPanel } from '../components/BottomPanel';
import { ChapterCheck } from '../components/ChapterCheck';
import { ChapterList } from '../components/ChapterList';
import { ChapterSidebar } from '../components/ChapterSidebar';
import { ClearDialog, type ClearRequest } from '../components/ClearDialog';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { Console } from '../components/Console';
import type { ChapterTarget } from '../components/ConsoleList';
import { CoverEditor } from '../components/CoverEditor';
import { EditorTabs } from '../components/EditorTabs';
import { ExportPanel } from '../components/ExportPanel';
import type { MenuAction } from '../components/Menu';
import { NarratingNow } from '../components/NarratingNow';
import { NarrationJobLine } from '../components/NarrationJobLine';
import { PanelLine } from '../components/PanelLine';
import { ProblemsList } from '../components/ProblemsList';
import { PublishPanel } from '../components/PublishPanel';
import { Reflow } from '../components/Reflow';
import { ReplaceMarkdownDialog } from '../components/ReplaceMarkdownDialog';
import { SelectionBar } from '../components/SelectionBar';
import { SpellCheckPanel } from '../components/SpellCheckPanel';
import { SplitBookDialog } from '../components/SplitBookDialog';
import { TtsState } from '../components/TtsState';
import { VoicePopover } from '../components/VoicePopover';
import type { SpellEditorActions, WorkspaceContext } from '../components/workspaceContext';
import { useBookDrawer } from '../hooks/useBookDrawer';
import { useBook } from '../hooks/useBooks';
import { useChapterCheck } from '../hooks/useChapterCheck';
import { useChapterKeys } from '../hooks/useChapterKeys';
import { useChapterRows } from '../hooks/useChapterRows';
import { useClearAudio } from '../hooks/useClearAudio';
import { useConsole } from '../hooks/useConsole';
import { useEditorTabs } from '../hooks/useEditorTabs';
import { tabKey } from '../lib/tabs';
import { useElementHeight } from '../hooks/useElementHeight';
import { useEscape } from '../hooks/useEscape';
import { useNarration } from '../hooks/useNarration';
import { useNarrationActions } from '../hooks/useNarrationActions';
import { useNarrationStorage } from '../hooks/useNarrationStorage';
import { useNumber } from '../hooks/useNumber';
import { useOnJobEnd } from '../hooks/useOnJobEnd';
import { usePublishRunning } from '../hooks/usePublish';
import { usePanelLayout, usePanelShortcut } from '../hooks/usePanelLayout';
import { useMarkdownRoundTrip } from '../hooks/useMarkdownRoundTrip';
import { useProofread } from '../hooks/useProofread';
import { useReflow } from '../hooks/useReflow';
import { useReview } from '../hooks/useReview';
import { useSpellcheck } from '../hooks/useSpellcheck';
import { useTtsStatus } from '../hooks/useTtsStatus';
import { filterSpellIssues, groupIssuesByChapter } from '../lib/spellcheck';
import { bookStatus, type BookAction } from '../lib/bookAction';
import type { StateFilter } from '../lib/chapterFilter';
import { formatBytes } from '../lib/formatBytes';
import { latestActivity } from '../lib/latestActivity';
import { hasAudio, needsNewTake } from '../lib/narrationState';
import { flushBook, onBookSaved, onBookState, pendingSaver, removeChapter, unsavedIn } from '../lib/saver';
import { modifierName } from '../lib/platform';
import { buildProblems } from '../lib/problems';
import { neighbourRow } from '../lib/selection';
import { tabPath } from '../lib/tabs';
import { useStudioEvents } from '../lib/studioEvents';
import { ttsProblem, ttsReach } from '../lib/ttsProblem';
import { speaks, spokenName, voiceLabel, voiceUnavailable } from '../lib/voices';

const NO_CHAPTERS: ChapterStat[] = [];
/** How long after a save the Chapter list and the narration states are loaded again. */
const RELOAD_AFTER_SAVE = 1500;
const RELOAD_RETRY = 3000;

/** Keyed by Book so a different Book never inherits the previous Book's tabs and panels. */
export function BookPage() {
  const { id = '' } = useParams();
  return <BookWorkspace key={id} id={id} />;
}

/** Whether deleting this Chapter would leave nothing but the Introduction, or nothing at all. */
const lastOfText = (chapters: ChapterStat[], c: ChapterStat) => chapters.length === 1 || (c.kind !== 'introduction' && !chapters.some((o) => o.id !== c.id && o.kind !== 'introduction'));

function BookWorkspace({ id }: { id: string }) {
  const { t } = useLingui();
  const { cid } = useParams();
  const outlet = useOutlet();
  const number = useNumber(); const choiceActions = useChoiceActions();
  const navigate = useNavigate();
  const book = useBook(id);
  const narration = useNarration(id);
  const { events: allEvents, cleared, run: studioRun } = useStudioEvents();
  const [error, setError] = useState('');
  /** A Chapter whose text could not be saved, which stopped the last action. */
  const [stuck, setStuck] = useState('');
  const chapters = book.status === 'ready' ? book.data.chapters : NO_CHAPTERS;
  const tts = useTtsStatus(book.status === 'ready' ? book.data.language : null);

  // Narration, as every part of the page needs it.
  const info = narration.status === 'ready' ? narration.data : null;
  const job = info?.job ?? null;
  const running = job?.state === 'running';
  const states = info?.chapters ?? null;
  const byChapter = useMemo(() => (states ? new Map(states.map((c) => [c.id, c])) : undefined), [states]);
  const voice = book.status === 'ready' ? book.data.voice : '';
  const ttsData = tts.status === 'ready' ? tts.data : null;
  const unavailable = voiceUnavailable(ttsData, voice, book.status === 'ready' ? book.data.language : '');
  const status = useMemo(() => bookStatus({ chapters, narration: info, voice, voiceUnavailable: unavailable }), [chapters, info, voice, unavailable]);
  const events = useMemo(() => allEvents.filter((e) => e.bookId === id), [allEvents, id]);
  // Clear empties the list, not what a running job shows.
  const jobEvents = useMemo(() => [...cleared.filter((e) => e.bookId === id), ...events], [cleared, events, id]);

  const { reload: reloadBook } = book;
  const { reload: reloadNarration } = narration;
  const { reload: reloadTts } = tts;
  const reload = useCallback(() => {
    reloadBook();
    reloadNarration();
  }, [reloadBook, reloadNarration]);
  // Changes when a merge, a split or an undo changed Chapter texts, so the open Chapter loads again.
  const [revision, setRevision] = useState(0);
  const structureChanged = useCallback(() => {
    reload();
    setRevision((n) => n + 1);
  }, [reload]);
  // A job that ends may have changed what the Book shows (the voice must match the server).
  useOnJobEnd(running, reloadBook);

  // The Chapter list: filter, number review, rows and selection.
  const [query, setQuery] = useState('');
  const [filter, setFilter] = useState<StateFilter>('all');
  const menuButton = useRef<HTMLButtonElement>(null);
  const review = useReview(menuButton);
  const reviewing = review.open;
  const reflowPage = useReview(menuButton, 'reflow');
  /** A page lies over the list and the Chapter: the Chapter review or the Reflow preview. */
  const overlay = reviewing || reflowPage.open;
  /** The Reflow preview was opened to undo. */
  const [askUndo, setAskUndo] = useState(false);
  const undoAsked = useCallback(() => setAskUndo(false), []);
  /** The Chapter asked to be deleted. */
  const [toDelete, setToDelete] = useState<string | null>(null);
  const deleted = useRef<string | null>(null);
  // Counts the saved changes of texts, so the list and the checks follow them without a request per key.
  const [saves, setSaves] = useState(0);
  // The same at once: a Chapter Check made before a save is out of date from that moment.
  const [edits, setEdits] = useState(0);
  const reloadAll = useRef(reload);
  useEffect(() => {
    reloadAll.current = reload;
  });
  useEffect(() => {
    let timer: number | undefined;
    const off = onBookSaved(id, () => {
      setEdits((n) => n + 1);
      window.clearTimeout(timer);
      timer = window.setTimeout(() => {
        reloadAll.current();
        setSaves((n) => n + 1);
      }, RELOAD_AFTER_SAVE);
    });
    return () => {
      off();
      window.clearTimeout(timer);
    };
  }, [id]);
  // The message about a Chapter that is not saved goes once its text is saved or given up.
  useEffect(() => onBookState(id, () => setStuck((chapterId) => (chapterId && pendingSaver(id, chapterId) ? chapterId : ''))), [id]);
  // Studio may be restarting: a load that failed after a good one is tried again by itself.
  const stale = book.status === 'ready' ? book.failure : undefined;
  useEffect(() => {
    if (!stale) return;
    const timer = window.setTimeout(book.reload, RELOAD_RETRY);
    return () => window.clearTimeout(timer);
  }, [book, stale]);
  /** What to do once the author agreed to leave a Chapter that is not saved; null when nothing is asked. */
  const [leaving, setLeaving] = useState<{ go: () => void } | null>(null);
  const check = useChapterCheck({ edits, bookId: id, book: book.status === 'ready' ? book.data : undefined, chapters, open: reviewing, onChanged: structureChanged, onError: setError });
  const reflow = useReflow({
    bookId: id,
    chapters,
    open: reflowPage.open,
    scope: reflowPage.chapterId,
    edits,
    hasAudio: (chapterId) => hasAudio(byChapter?.get(chapterId)),
    save: () => saveFirst(),
    onChanged: structureChanged,
    onError: setError,
  });
  const list = useChapterRows({ chapters, narration: byChapter, gaps: check.gaps, query, filter, currentId: cid });
  /** Asks before `go` leaves a Chapter whose saving fails. Returns false when nothing was asked. */
  const guardUnsaved = useCallback(
    (go: () => void) => {
      const state = cid ? pendingSaver(id, cid)?.snapshot().state : undefined;
      if (!state || state === 'saving' || state === 'saved') return false;
      setLeaving({ go });
      return true;
    },
    [id, cid]
  );
  const leaveVia = (go: () => void) => {
    if (!guardUnsaved(go)) go();
  };
  const tabs = useEditorTabs(id, book.status === 'ready' ? chapters : null, overlay, leaveVia);
  const chapterById = useMemo(() => new Map(chapters.map((c) => [c.id, c])), [chapters]);
  const problems = useMemo(() => buildProblems({ chapters, narration: states, gaps: check.gaps }), [chapters, states, check.gaps]);

  // Narrating and clearing.
  const act = useNarrationActions({ bookId: id, onChanged: reload, onError: setError });
  const [storageTick, setStorageTick] = useState(0);
  const storage = useNarrationStorage(id, `${job?.state ?? ''}:${storageTick}`);
  const files = storage.status === 'ready' ? storage.data : null;
  const afterClear = useCallback(() => {
    reload();
    setStorageTick((n) => n + 1);
  }, [reload]);
  const clearing = useClearAudio({ bookId: id, onChanged: afterClear, onError: setError });
  const [toClear, setToClear] = useState<ClearRequest | null>(null);
  const [splitOpen, setSplitOpen] = useState(false);
  const chapterByIdRef = useRef(chapterById);
  useEffect(() => {
    chapterByIdRef.current = chapterById;
  }, [chapterById]);
  const flushChapter = useCallback(
    async (chapterId: string) => {
      setStuck('');
      const failed = await flushBook(
        id,
        (targetId) => targetId === chapterId,
        (targetId) => {
          const c = chapterByIdRef.current.get(targetId);
          return c !== undefined && choiceOf(c) === 'leaveOut';
        }
      );
      if (failed.length === 0) return true;
      setStuck(failed[0]);
      return false;
    },
    [id]
  );
  const markdownRoundTrip = useMarkdownRoundTrip({
    bookId: id,
    flushChapter,
    onApplied: structureChanged,
    onError: setError,
  });
  const spellEditorRef = useRef<{ chapterId: string; actions: SpellEditorActions } | null>(null);
  const registerSpellEditorActions = useCallback((chapterId: string, actions: SpellEditorActions | null) => {
    if (actions) spellEditorRef.current = { chapterId, actions };
    else if (spellEditorRef.current?.chapterId === chapterId) spellEditorRef.current = null;
  }, []);
  const spell = useSpellcheck({
    bookId: id,
    language: book.status === 'ready' ? book.data.language : 'en',
    chapters,
    onApplied: () => {
      reload();
    },
  });
  const beforeStartProofread = useCallback(async () => {
    if (!cid) return true;
    return flushChapter(cid);
  }, [cid, flushChapter]);
  const proofread = useProofread({
    bookId: id,
    chapterId: cid ?? '',
    events: allEvents,
    run: studioRun,
    beforeStart: beforeStartProofread,
    beforeStartError: t`Not saved yet, so nothing was done. Try again once the text is saved.`,
  });
  const proofreadVisible = useMemo(
    () => filterSpellIssues(proofread.issues, spell.filter, spell.ignored),
    [proofread.issues, spell.filter, spell.ignored]
  );
  const mergedVisibleIssues = useMemo(
    () => [...spell.visibleIssues, ...proofreadVisible],
    [spell.visibleIssues, proofreadVisible]
  );
  const mergedGroups = useMemo(
    () => groupIssuesByChapter(mergedVisibleIssues, chapters),
    [mergedVisibleIssues, chapters]
  );
  const mergedTotalCount = useMemo(
    () => spell.totalCount + filterSpellIssues(proofread.issues, 'all', spell.ignored).length,
    [spell.totalCount, proofread.issues, spell.ignored]
  );

  // Layout.
  const [middleRef, middleHeight] = useElementHeight();
  const panel = usePanelLayout(id, middleHeight);
  usePanelShortcut(panel.toggle);
  const consoleVisible = panel.open && panel.tab === 'narration';
  const spellVisible = panel.open && panel.tab === 'spellcheck';
  const { dictLoaded: spellDictLoaded, loadDictionaries: loadSpellDicts } = spell;
  useEffect(() => {
    if (spellVisible && !spellDictLoaded) void loadSpellDicts();
  }, [spellVisible, spellDictLoaded, loadSpellDicts]);
  const spellcheckBridge = useMemo(
    () => ({
      bookIssues: spell.issues,
      ignored: spell.ignored,
      filter: spell.filter,
      dictVersion: spell.dictVersion,
      jumpTarget: spell.jumpTarget,
      clearJumpTarget: spell.clearJumpTarget,
      setChapterIssues: spell.setChapterIssues,
      ignoreIssue: spell.ignoreIssue,
      removeIssueById: spell.removeIssueById,
      addBookWord: spell.addBookWord,
      addStudioWord: spell.addStudioWord,
      applyChapterAll: spell.applyChapterAll,
      registerEditorActions: registerSpellEditorActions,
    }),
    [
      spell.issues,
      spell.ignored,
      spell.filter,
      spell.dictVersion,
      spell.jumpTarget,
      spell.clearJumpTarget,
      spell.setChapterIssues,
      spell.ignoreIssue,
      spell.removeIssueById,
      spell.addBookWord,
      spell.addStudioWord,
      spell.applyChapterAll,
      registerSpellEditorActions,
    ]
  );
  const proofreadBridge = useMemo(
    () => ({
      issues: proofread.issues,
      running: proofread.running,
      batch: proofread.batch,
      unconfiguredHint: proofread.unconfiguredHint,
      error: proofread.error,
      start: proofread.start,
      cancel: proofread.cancel,
      dismiss: proofread.dismiss,
      refresh: proofread.refresh,
      applyAcceptedIssue: proofread.applyAcceptedIssue,
      removeIssueById: proofread.removeIssueById,
      removeDictWord: proofread.removeDictWord,
      clearHint: proofread.clearHint,
    }),
    [
      proofread.issues,
      proofread.running,
      proofread.batch,
      proofread.unconfiguredHint,
      proofread.error,
      proofread.start,
      proofread.cancel,
      proofread.dismiss,
      proofread.refresh,
      proofread.applyAcceptedIssue,
      proofread.removeIssueById,
      proofread.removeDictWord,
      proofread.clearHint,
    ]
  );
  const log = useConsole(id, allEvents, studioRun, consoleVisible);
  const panelToggle = useRef<HTMLButtonElement>(null);
  const voiceButton = useRef<HTMLButtonElement>(null);
  const column = useRef<HTMLElement>(null);
  const [voiceOpen, setVoiceOpen] = useState(false);
  const drawer = useBookDrawer(menuButton);
  // A publish starts in the drawer, so it is asked again when that changes and when the preview opens.
  const { running: publishing, note: notePublishing } = usePublishRunning(id, `${drawer.tab}:${reflowPage.open}:${revision}`);
  useEscape(!overlay && drawer.tab === null && list.chosen.length > 0, list.clear);
  useChapterKeys((delta) => {
    if (overlay) return; // the list and the Chapter are not shown
    const next = neighbourRow(chapters.map((c) => c.id), list.rows.map((c) => c.id), cid, delta);
    if (!next) return;
    // The page in the column is replaced; focus that was in it stays in the column.
    leaveVia(() => {
      if (column.current?.contains(document.activeElement)) column.current.focus({ preventScroll: true });
      tabs.open(tabs.activeKey?.startsWith('preview:') ? 'preview' : 'chapter', next);
    });
  });

  // An undo in the review can remove the Chapter behind it: go to the active tab instead.
  const gone = !overlay && cid !== undefined && chapters.length > 0 && !chapterById.has(cid);
  const behind = useRef({ reviewed: reviewing, to: '' });
  useEffect(() => {
    const tab = tabs.tabs.find((x) => x.key === tabs.activeKey && x.chapterId !== cid);
    behind.current.to = tab ? tabPath(id, tab) : `/books/${id}`;
  });
  useEffect(() => {
    if (overlay) behind.current.reviewed = true;
    else if (behind.current.reviewed) {
      behind.current.reviewed = false;
      if (gone) navigate(behind.current.to, { replace: true });
    }
  }, [overlay, gone, navigate]);

  // A deleted Chapter takes its row and its page, and the button that had the focus, with them.
  useEffect(() => {
    // An open one is gone only once another page has taken its place.
    if (!deleted.current || deleted.current === cid || chapters.some((c) => c.id === deleted.current)) return;
    deleted.current = null;
    if (!document.activeElement || document.activeElement === document.body) document.querySelector<HTMLElement>('[data-testid="chapter-scroller"]')?.focus({ preventScroll: true });
  }, [chapters, cid]);

  // Saving Book details.
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState(false);

  async function run(action: () => Promise<unknown>, after = reload) {
    setError('');
    try {
      await action();
      after();
      return true;
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      return false;
    }
  }

  if (book.status === 'loading') {
    return (
      <p role="status" className="p-6 text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }
  if (book.status === 'error') {
    // A link of the Console can lead to a Book that was deleted since.
    return (
      <div className="grid justify-items-start gap-3 p-6">
        <p role="alert" className="text-error">
          {book.message}
        </p>
        <Link to="/" className="text-primary underline">
          <Trans>All books</Trans>
        </Link>
      </div>
    );
  }
  const data = book.data;
  const introduction = chapters.find((c) => c.kind === 'introduction');
  const voices = tts.status === 'ready' ? tts.data.voices : [];
  const voiceName = spokenName(voices, data.voice);
  const stuckTitle = chapterById.get(stuck)?.title ?? '';
  /** A Chapter that is neither narrated nor published: nothing waits for its text. */
  const publishedNowhere = (chapterId: string) => {
    const c = chapterById.get(chapterId);
    return c !== undefined && choiceOf(c) === 'leaveOut';
  };
  /** Saves what an action needs, all of the Book unless said otherwise. When that fails, says which Chapter stops it. */
  async function saveFirst(needed?: (chapterId: string) => boolean) {
    setStuck('');
    const failed = await flushBook(id, needed, (chapterId) => publishedNowhere(chapterId));
    if (failed.length === 0) return true;
    setStuck(failed[0]);
    return false;
  }
  /** Runs `then` once what it works on is saved. */
  function afterSaving(then: () => void, needed?: (chapterId: string) => boolean) {
    if (!unsavedIn(id)) {
      setStuck('');
      return then();
    }
    setError('');
    void saveFirst(needed).then((ok) => ok && then());
  }
  const only = (ids: string[]) => (chapterId: string) => ids.includes(chapterId);
  const introductionOnly = only(introduction ? [introduction.id] : []);
  const nextOf = (chapterId: string) => {
    const at = chapters.findIndex((c) => c.id === chapterId);
    const next = at >= 0 ? chapters[at + 1] : undefined;
    return next && next.kind !== 'introduction' && chapters[at].kind !== 'introduction' ? next.id : '';
  };
  async function mergeNext(chapterId: string) {
    const next = nextOf(chapterId);
    // Both texts must be saved, or the merge would move an older one. The next Chapter goes.
    const done = await removeChapter(id, next, () => saveFirst(only([chapterId, next])), () => booksApi.mergeNext(id, chapterId));
    if (done) structureChanged();
    return done;
  }

  function saveMeta(meta: MetadataInput) {
    const save = async () => {
      setSaving(true);
      setSaved(false);
      // The Introduction is rewritten with the details, so an open one loads again.
      setSaved(await run(() => booksApi.updateMetadata(id, meta), introduction ? structureChanged : reload));
      setSaving(false);
    };
    // An edit of the Introduction must be saved first, or the new details would rewrite it.
    afterSaving(() => void save(), introductionOnly);
  }

  async function deleteChapter(chapterId: string) {
    setToDelete(null);
    deleted.current = chapterId;
    // Deleting takes what was typed with it, so nothing is saved first.
    if (await run(() => removeChapter(id, chapterId, async () => true, () => booksApi.deleteChapter(id, chapterId)))) setStorageTick((n) => n + 1);
    else deleted.current = null;
  }

  async function addIntroduction() {
    let added = '';
    if (!(await run(async () => (added = (await booksApi.addIntroduction(id, voiceName)).id)))) return;
    // By address, not by tab: the list does not have the new Chapter yet, and a tab for it would be pruned.
    const go = () => {
      panel.restore();
      navigate(`/books/${id}/chapters/${added}`);
    };
    leaveVia(go);
  }

  // Why narration cannot start. The bar shows it unless its own words already say so.
  const trouble = ttsProblem(tts);
  const voicesError = ttsData?.voicesError ?? '';
  let blocked = '';
  let showBlocked = false;
  if (running) blocked = t`Narration is running`;
  else if (!info) {
    blocked = narration.status === 'error' ? narration.message : t`Checking narration status…`;
    showBlocked = true;
  } else if (trouble) {
    const why = {
      checking: t`Checking the TTS service…`,
      error: tts.status === 'error' ? tts.message : '',
      voices: t`The added voices cannot be read. Fix the settings file and reload. ${voicesError}`,
      unreachable: t`The TTS service is not reachable. Start it and reload.`,
      refused: t`The TTS service refused the token. Run audiobook setup and restart Studio.`,
      'no-ffmpeg': t`ffmpeg was not found. Install it to create audio.`,
    };
    blocked = why[trouble];
    showBlocked = true;
  } else if (act.busy === 'start') blocked = t`Starting narration…`;
  else if (ttsData?.api === 'openai' && !voices.some((v) => speaks(v, data.language))) {
    blocked = t`Add a voice for the language of this book first`;
    showBlocked = true;
  } else if (!data.voice) blocked = t`Choose and save a narrator voice first`;
  else if (unavailable) {
    blocked = t`The voice of this book is not available now. Choose another voice.`;
    showBlocked = true;
  }

  /** Narrates the named Chapters. When one is up to date they are all made again; otherwise finished passages are reused. */
  const narrate = async (ids: string[]) => {
    setError('');
    if (!(await saveFirst(only(ids)))) return false;
    // Asked after the save: a Chapter it made Outdated keeps its finished passages.
    let now;
    try {
      now = (await narrationApi.get(id)).chapters;
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      return false;
    }
    return act.start(ids, ids.some((x) => needsNewTake(now.find((c) => c.id === x))));
  };
  const toNarrate = (chapterId: string) => !chapterById.get(chapterId)?.excluded;
  const narrateRemaining = () => afterSaving(() => void act.start([]), toNarrate);
  /** Exactly the outdated Chapters, reusing every passage that did not change. */
  const narrateOutdated = () => afterSaving(() => void act.start(status.outdated), only(status.outdated));

  function openDrawer(tab: 'details' | 'publish' | 'export') {
    afterSaving(() => {
      panel.restore(); // a maximized panel would hide the drawer
      setSaved(false);
      if (overlay) (reviewing ? review : reflowPage).close(() => drawer.open(tab));
      else drawer.open(tab);
    }, tab === 'details' ? introductionOnly : undefined);
  }
  /** Opens the review in place of the list and the Chapter, at the headings of one Chapter when given. */
  function openReview(chapterId = '') {
    const show = () => {
      panel.restore();
      void review.show(chapterId);
    };
    review.remember();
    afterSaving(() => {
      if (drawer.tab === null) show();
      else if (!drawer.guard(show)) {
        drawer.close();
        show();
      }
    });
  }
  /** Opens the Reflow preview, of one Chapter when given, after everything typed is saved. */
  function openReflow(chapterId = '', undo = false) {
    const show = () => {
      panel.restore();
      setAskUndo(undo);
      void reflowPage.show(chapterId);
    };
    reflowPage.remember();
    afterSaving(() => {
      if (drawer.tab === null) show();
      else if (!drawer.guard(show)) {
        drawer.close();
        show();
      }
    });
  }
  const onScreen = (chapterId: string) => chapterId === cid && tabs.activeKey === tabKey('chapter', chapterId);
  function openChapter(kind: 'chapter' | 'preview', chapterId: string) {
    const go = () => {
      panel.restore();
      tabs.open(kind, chapterId); // a new page, so an open review closes
    };
    if (kind === 'chapter' && chapterId === cid) go();
    else if (kind === 'preview') afterSaving(() => leaveVia(go), only([chapterId]));
    else leaveVia(go);
  }

  /** The Versions of a Chapter show in its page, with their own entry in the browser's history. */
  function openVersions(chapterId: string) {
    const go = () => {
      panel.restore();
      if (!tabs.open('chapter', chapterId)) return; // every tab is pinned, which the tabs say
      // After the tab's own navigation, so Back leads to the text.
      window.setTimeout(() => void navigate(`/books/${id}/chapters/${chapterId}`, { state: { versions: true } }));
    };
    afterSaving(() => (chapterId === cid ? go() : leaveVia(go)), only([chapterId]));
  }

  function runPrimary(action: BookAction) {
    if (action === 'pause') void act.pause();
    else if (action === 'choose-voice') setVoiceOpen(true);
    else if (action === 'resume') afterSaving(() => void act.start(status.remaining), only(status.remaining));
    else if (action === 'narrate') narrateRemaining();
    else openDrawer('publish');
  }

  const setChoice = (ids: string[], choice: ChapterChoice) => run(() => booksApi.setChoice(id, ids, choice));

  // Why nothing can be cleared now; shared by the Book's and the Chapters' menus.
  const clearBlocked = running ? t`Pause narration to clear` : files ? '' : storage.status === 'error' ? storage.message : t`Loading…`;
  const pausedJob = status.remaining.length > 0;
  /** Why nothing can be reflowed or undone now; empty when it can. */
  const reflowHeld = running ? t`Narration is running` : publishing ? t`A publish is running` : info ? '' : narration.status === 'error' ? narration.message : t`Checking narration status…`;
  const noneLong = t`No paragraph is long`;

  function bookMenu(): MenuAction[] {
    const target = cid ?? chapters.find((c) => choiceOf(c) !== 'leaveOut')?.id;
    const size = formatBytes(files?.cacheBytes ?? 0);
    const nothing = t`Nothing to clear`;
    const outdated = status.outdated.length;
    const outdatedCount = number(outdated);
    const hasCache = (files?.cacheBytes ?? 0) > 0;
    return [
      ...(status.narrateToo ? [{ id: 'narrate', label: t`Narrate remaining`, onSelect: narrateRemaining, reason: blocked || undefined }] : []),
      ...(outdated > 0 ? [{ id: 'narrate-outdated', label: t`Narrate outdated (${outdatedCount})`, onSelect: narrateOutdated, reason: blocked || undefined }] : []),
      { id: 'preview', label: t`Preview`, separated: status.narrateToo || outdated > 0, onSelect: () => target && openChapter('preview', target), reason: target ? undefined : t`Every chapter is set to Leave out` },
      { id: 'details', label: t`Book details`, separated: true, onSelect: () => openDrawer('details') },
      ...(introduction ? [] : [{ id: 'introduction', label: t`Add Introduction`, onSelect: () => void addIntroduction() }]),
      { id: 'publish', label: t`Publish`, onSelect: () => openDrawer('publish') },
      { id: 'export', label: t`Export`, onSelect: () => openDrawer('export') },
      { id: 'numbers', label: t`Chapter numbers`, separated: true, onSelect: () => openReview() },
      {
        id: 'split-book',
        label: t`Split book…`,
        onSelect: () => afterSaving(() => setSplitOpen(true)),
        reason: chapters.some((c) => c.kind !== 'introduction') ? undefined : t`No chapters to split`,
      },
      { id: 'reflow', label: t`Reflow long paragraphs…`, onSelect: () => openReflow(), reason: reflowHeld || (chapters.some((c) => c.longParagraphCount) ? undefined : noneLong) },
      ...(data.undoReflow ? [{ id: 'undo-reflow', label: t`Undo reflow…`, onSelect: () => openReflow('', true), reason: reflowHeld || undefined }] : []),
      {
        id: 'clear-cache',
        label: files ? t`Clear chunk cache (${size})` : t`Clear chunk cache`,
        separated: true,
        danger: true,
        onSelect: () => setToClear({ kind: 'cache' }),
        reason: clearBlocked || (hasCache ? undefined : nothing),
      },
      {
        id: 'clear-audio',
        label: t`Clear audio`,
        danger: true,
        onSelect: () => setToClear({ kind: 'audio' }),
        reason: clearBlocked || (pausedJob ? t`Narration is paused. Resume or narrate remaining first.` : hasCache || (files?.audioChapters ?? 0) > 0 ? undefined : nothing),
      },
    ];
  }

  /** What a Chapter's menu offers besides narrating: the same in its row and on its page. */
  function chapterMenu(c: ChapterStat, inRow: boolean): MenuAction[] {
    const audio = hasAudio(byChapter?.get(c.id));
    const last = chapters.at(-1)?.id === c.id;
    const headings = inRow ? check.ticked.filter((r) => r.chapterId === c.id).length : 0;
    const actions: MenuAction[] = [
      { id: 'preview', label: t`Preview`, onSelect: () => openChapter('preview', c.id) },
      { id: 'versions', label: t`Versions`, onSelect: () => openVersions(c.id) },
      {
        id: 'copy-markdown',
        label: t`Copy Markdown`,
        separated: true,
        onSelect: () => void markdownRoundTrip.copyMarkdown({ chapterId: c.id, chapterTitle: c.title }),
      },
      {
        id: 'replace-markdown',
        label: t`Replace from Markdown…`,
        onSelect: () => void markdownRoundTrip.openReplace({ chapterId: c.id, chapterTitle: c.title }),
        reason: running ? t`Narration is running` : publishing ? t`A publish is running` : undefined,
      },
      ...choiceActions(
        (choice) => (choice === choiceOf(c) ? t`Current choice` : undefined),
        (choice) => {
          void setChoice([c.id], choice).then((ok) => {
            if (ok && !inRow) tabs.pinChapter(c.id);
          });
        }
      ),
    ];
    // The Introduction is never split or merged.
    if (c.kind !== 'introduction') {
      actions.push({
        id: 'merge',
        label: t`Merge with next chapter`,
        onSelect: () => {
          setError('');
          void mergeNext(c.id).then(
            (ok) => {
              if (ok && !inRow) tabs.pinChapter(c.id);
            },
            (err: unknown) => setError(err instanceof Error ? err.message : String(err))
          );
        },
        reason: last ? t`This is the last chapter` : undefined,
      });
      actions.push({ id: 'reflow', label: t`Reflow long paragraphs…`, onSelect: () => openReflow(c.id), reason: reflowHeld || (c.longParagraphCount ? undefined : noneLong) });
    }
    if (inRow) {
      actions.unshift({
        id: 'narrate',
        label: audio ? t`Narrate again` : t`Narrate`,
        onSelect: () => void narrate([c.id]),
        reason: c.excluded ? t`Only chapters set to Narrate are narrated.` : blocked || undefined,
      });
    }
    if (headings > 0) {
      actions.push({ id: 'split', label: t`Split at headings (${headings})…`, onSelect: () => openReview(c.id) });
    }
    // Leftover passage files of an unfinished narration can be cleared too, so a Chapter can start clean.
    if (audio || files?.chapters[c.id]) {
      actions.push({ id: 'clear', label: t`Clear audio`, separated: true, danger: true, onSelect: () => setToClear({ kind: 'chapter', chapterId: c.id }), reason: clearBlocked || undefined });
    }
    actions.push({
      id: 'delete',
      label: t`Delete Chapter`,
      separated: true,
      danger: true,
      onSelect: () => setToDelete(c.id),
      reason: running ? t`Narration is running` : lastOfText(chapters, c) ? t`A book needs at least one chapter` : undefined,
    });
    return actions;
  }

  function confirmClear(request: ClearRequest) {
    setToClear(null);
    if (request.kind === 'cache') void clearing.clearCache();
    else if (request.kind === 'audio') void clearing.clearAudio();
    else void clearing.clearChapter(request.chapterId);
  }

  /** Where the Chapter of a Console row leads. One that was deleted stays as plain text. */
  function chapterTarget(e: ConsoleEntry): ChapterTarget {
    const chapterId = e.chapterId;
    if (!chapterId || !e.bookId) return null;
    if (e.bookId === id) return chapterById.has(chapterId) ? { open: () => openChapter('chapter', chapterId) } : null;
    const to = `/books/${e.bookId}/chapters/${chapterId}`;
    return {
      to,
      follow: (event) => {
        if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
        const leave = () => void navigate(to);
        if (drawer.guard(() => leaveVia(leave)) || guardUnsaved(leave)) event.preventDefault();
      },
    };
  }

  const acceptSpellIssue = async (issue: SpellIssue) => {
    const first = issue.suggestions[0];
    if (!first) return;
    // Open Chapters handle acceptance entirely inside ChapterPage so unsaved TipTap edits are never clobbered.
    if (issue.chapterId === cid && spellEditorRef.current?.chapterId === cid) {
      await spellEditorRef.current.actions.acceptIssue(issue, first);
      return;
    }
    try {
      const ch = await booksApi.chapter(id, issue.chapterId);
      const res = await spell.applyChapterAll(issue.chapterId, ch.version, [issue], { partial: true });
      if (res && issue.chapterId === cid) {
        if (issue.source === 'llm') void proofread.refresh();
        setRevision((n) => n + 1);
      }
    } catch (err) {
      spell.setError(err instanceof Error ? err.message : String(err));
    }
  };
  const acceptAllSpellChapter = async (chapterId: string, chapterIssues: readonly SpellIssue[]) => {
    if (chapterId === cid && spellEditorRef.current?.chapterId === cid) {
      await spellEditorRef.current.actions.applyAll(chapterIssues);
      return;
    }
    try {
      const ch = await booksApi.chapter(id, chapterId);
      const res = await spell.applyChapterAll(chapterId, ch.version, chapterIssues);
      if (res && chapterId === cid) {
        void proofread.refresh();
        setRevision((n) => n + 1);
      }
    } catch (err) {
      spell.setError(err instanceof Error ? err.message : String(err));
    }
  };
  const jumpToSpellIssue = (issue: SpellIssue) => {
    spell.requestJump(issue);
    openChapter('chapter', issue.chapterId);
  };

  const context: WorkspaceContext = {
    reload,
    chapters,
    voiceName,
    pinChapter: tabs.pinChapter,
    revision,
    structureChanged,
    previousOf: (chapterId) => chapters[chapters.findIndex((c) => c.id === chapterId) - 1]?.id ?? '',
    nextOf,
    mergeNext,
    choiceOf: (chapterId) => {
      const c = chapterById.get(chapterId);
      return c ? choiceOf(c) : 'narrate';
    },
    statusOf: (chapterId) => byChapter?.get(chapterId),
    blocked,
    narrate: (ids) => void narrate(ids),
    chapterMenu: (chapterId) => {
      const c = chapterById.get(chapterId);
      return c ? chapterMenu(c, false) : [];
    },
    spellcheck: spellcheckBridge,
    proofread: proofreadBridge,
  };
  const chosenToNarrate = list.chosen.filter((c) => !c.excluded).map((c) => c.id);
  const chosenBy: Record<ChapterChoice, number> = { narrate: 0, text: 0, leaveOut: 0 };
  for (const c of list.chosen) chosenBy[choiceOf(c)]++;
  // Changes when a narration job starts or ends, so Export and Publish ask for their checks again. It does
  // not change per finished Chapter: each check reads every Chapter, so that would be quadratic.
  // The id too: a short job can start and end between two answers, which leaves the state as it was.
  const narrationKey = job ? `${job.id ?? ''}:${job.state}` : '';
  const reach = ttsReach(tts);

  return (
    <div className="flex h-full flex-col">
      <BookActionBar
        title={data.title}
        status={status}
        loaded={info !== null}
        blocked={blocked}
        showBlocked={showBlocked}
        busy={act.busy !== ''}
        voiceLabel={data.voice ? voiceLabel(voices.find((v) => v.id === data.voice) ?? { id: data.voice }) : ''}
        speed={data.speed || 1}
        voiceUnavailable={unavailable}
        voiceOpen={voiceOpen}
        onVoice={() => setVoiceOpen((v) => !v)}
        voiceButton={voiceButton}
        voicePopover={
          voiceOpen ? (
            <VoicePopover
              voice={data.voice}
              speed={data.speed || 1}
              language={data.language}
              voices={voices}
              loaded={tts.status !== 'loading'}
              running={running}
              canPreview={reach === 'reachable'}
              api={ttsData?.api ?? 'audiobook'} voicesError={ttsData?.voicesError}
              onVoicesChanged={reloadTts}
              onSave={async (v, speed) => {
                // The Introduction is rewritten with the voice's name, so only it must be saved.
                if (!(await saveFirst(introductionOnly))) return t`Not saved yet, so nothing was done. Try again once the text is saved.`;
                const refused = await act.saveVoice(v, speed, spokenName(voices, v));
                reloadTts();
                // The Introduction says the voice's name.
                if (!refused && introduction) setRevision((n) => n + 1);
                return refused;
              }}
              onClose={() => setVoiceOpen(false)}
              trigger={voiceButton}
            />
          ) : null
        }
        onAction={runPrimary}
        onShowOutdated={() => {
          panel.restore();
          review.close();
          reflowPage.close();
          setFilter('outdated');
        }}
        onLeave={(e) => {
          // Modified clicks open another tab and leave this one as it is.
          if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
          const leave = () => void navigate('/');
          if (drawer.guard(() => leaveVia(leave)) || guardUnsaved(leave)) e.preventDefault();
        }}
        menu={bookMenu}
        menuButton={menuButton}
        signOutGuard={drawer.guard}
      />
      {error ? (
        <p role="alert" className="shrink-0 border-b border-surface-high px-4 py-2 text-sm text-error">
          {error}
        </p>
      ) : null}
      {markdownRoundTrip.copyNotice ? (
        <p role="status" className="shrink-0 border-b border-surface-high bg-surface-low px-4 py-2 text-sm text-primary">
          <Trans>Markdown copied to clipboard.</Trans>
        </p>
      ) : null}
      {stale ? (
        <div role="alert" className="flex shrink-0 items-center gap-3 border-b border-surface-high px-4 py-2 text-sm text-error">
          <p className="min-w-0 truncate">
            <Trans>The book could not be loaded again: {stale}</Trans>
          </p>
          <button type="button" onClick={book.reload} className="min-h-8 shrink-0 rounded-lg bg-surface-high px-3 text-primary hover:bg-surface-highest">
            <Trans>Try again</Trans>
          </button>
        </div>
      ) : null}
      {stuck && chapterById.has(stuck) ? (
        <div role="alert" className="flex shrink-0 items-center gap-3 border-b border-surface-high px-4 py-2 text-sm text-error">
          <p className="min-w-0 truncate">
            <Trans>“{stuckTitle}” is not saved, so nothing was done.</Trans>
          </p>
          <button type="button" onClick={() => openChapter('chapter', stuck)} className="min-h-8 shrink-0 rounded-lg bg-surface-high px-3 text-primary hover:bg-surface-highest">
            <Trans>Open chapter</Trans>
          </button>
        </div>
      ) : null}
      <div ref={middleRef} className="flex min-h-0 flex-1 flex-col">
        {reviewing ? (
          <div className={panel.maximized ? 'hidden' : 'flex min-h-0 flex-1'}>
            <ChapterCheck
              key={review.chapterId}
              bookId={id}
              check={check}
              startAt={review.chapterId}
              canUndo={data.undoSplit}
              blocked={running ? t`Narration is running; splitting chapters waits until it finishes.` : ''}
              withAudio={check.groups.filter((g) => hasAudio(byChapter?.get(g.chapterId)) && g.rows.some((r) => r.ticked)).length}
              onClose={() => review.close()}
            />
          </div>
        ) : null}
        {reflowPage.open ? (
          <div className={panel.maximized ? 'hidden' : 'flex min-h-0 flex-1'}>
            <Reflow
              key={reflowPage.chapterId}
              bookId={id}
              reflow={reflow}
              titleOf={(chapterId) => chapterById.get(chapterId)?.title ?? ''}
              hasAudio={(chapterId) => hasAudio(byChapter?.get(chapterId))}
              canUndo={data.undoReflow === true}
              blocked={reflowHeld}
              askUndo={askUndo}
              onAsked={undoAsked}
              onClose={() => reflowPage.close()}
            />
          </div>
        ) : null}
        {/* Stays in place behind the review and the preview, so the editor keeps its cursor and undo history. */}
        <div className={panel.maximized || overlay ? 'hidden' : 'relative flex min-h-0 flex-1'}>
          <ChapterSidebar
            query={query}
            onQuery={setQuery}
            filter={filter}
            onFilter={setFilter}
            shown={list.rows.length}
            total={chapters.length}
            outdated={{ count: status.outdated.length, blocked, onNarrate: narrateOutdated }}
            selection={
              list.chosen.length > 0 ? (
                <SelectionBar
                  count={list.chosen.length}
                  chosen={chosenBy}
                  again={chosenToNarrate.some((x) => hasAudio(byChapter?.get(x)))}
                  blocked={blocked}
                  onNarrate={() => void narrate(chosenToNarrate).then((ok) => ok && list.clear())}
                  onChoice={(choice) => void setChoice(list.chosen.map((c) => c.id), choice).then((ok) => ok && list.clear())}
                  onClear={list.clear}
                />
              ) : null
            }
            selectAll={{ ...list.head, onToggle: list.toggleAll }}
            joined={{ count: check.offered, front: check.offeredFront, onReview: () => openReview(), onDismiss: check.dismiss }}
          >
            <ChapterList
              bookId={id}
              rows={list.rows}
              narration={byChapter}
              job={job}
              gaps={filter === 'gaps' ? check.gaps : undefined}
              currentId={cid}
              selected={list.selected}
              onSelect={list.select}
              // Clicking the Chapter on screen leaves nothing.
              onOpen={(chapterId) => (onScreen(chapterId) ? tabs.open('chapter', chapterId) : leaveVia(() => tabs.open('chapter', chapterId)))}
              onPin={(chapterId) => (onScreen(chapterId) ? tabs.open('chapter', chapterId, true) : leaveVia(() => tabs.open('chapter', chapterId, true)))}
              actions={(c) => chapterMenu(c, true)}
            />
          </ChapterSidebar>
          {/* The drawer lies over the right side. A wide window makes room for it; a narrow one has none to give. */}
          <div data-chapter-column="" className={`flex min-w-0 flex-1 flex-col ${drawer.tab ? 'xl:mr-[440px]' : ''}`}>
            <EditorTabs
              tabs={tabs.tabs}
              activeKey={tabs.activeKey}
              chapters={chapterById}
              onSelect={(key) => (key === tabs.activeKey ? tabs.select(key) : leaveVia(() => tabs.select(key)))}
              onClose={(key) => (key === tabs.activeKey ? leaveVia(() => tabs.close(key)) : tabs.close(key))}
              onCloseOthers={(key) => (key === tabs.activeKey ? tabs.keepOnly(key) : leaveVia(() => tabs.keepOnly(key)))}
              onCloseAll={() => leaveVia(tabs.closeEverything)}
              onPin={tabs.pin}
              panelId="editor-panel"
            />
            {tabs.notice ? (
              <p role="status" className="border-b border-surface-high px-6 py-1.5 text-sm text-on-surface-variant">
                <Trans>Every open tab is pinned. Close or unpin one to open another chapter.</Trans>
              </p>
            ) : null}
            <section
              ref={column}
              tabIndex={-1}
              id="editor-panel"
              role={tabs.activeKey ? 'tabpanel' : undefined}
              aria-labelledby={tabs.activeKey ? `editor-tab-${tabs.activeKey}` : undefined}
              className="min-h-0 flex-1 outline-none"
            >
              {outlet ? (
                <Outlet context={context} />
              ) : (
                <p className="p-6 text-on-surface-variant">
                  <Trans>Select a chapter to read and edit it.</Trans>
                </p>
              )}
            </section>
          </div>
          {drawer.tab ? (
            <BookDrawer
              tab={drawer.tab}
              opened={drawer.opened}
              saved={saved ? data.updatedAt : ''}
              onTab={(tab) => {
                drawer.setTab(tab);
                if (tab !== 'details') void saveFirst();
              }}
              onClose={drawer.requestClose}
              details={
                <>
                  <CoverEditor book={data} onChanged={reloadBook} onError={setError} />
                  <BookMetadataForm
                    key={`${data.title}|${data.author}|${data.language}|${data.series ?? ''}|${data.seriesIndex ?? 0}|${JSON.stringify(data.contributors)}|${data.credits}`}
                    book={data}
                    saving={saving}
                    onSave={saveMeta}
                    onDirtyChange={drawer.setDirty}
                  />
                  {saved && !drawer.dirty ? (
                    <p role="status" className="text-sm text-on-surface-variant">
                      <Trans>Saved.</Trans>
                    </p>
                  ) : null}
                </>
              }
              publish={<PublishPanel key={id} bookId={id} title={data.title} refreshKey={`${data.updatedAt}:${narrationKey}:${storageTick}:${saves}:${revision}`} save={() => saveFirst()} onRunning={notePublishing} narrating={running} />}
              exportPanel={<ExportPanel bookId={id} refreshKey={`${data.updatedAt}:${narrationKey}:${storageTick}:${saves}:${revision}`} save={() => saveFirst()} />}
            />
          ) : null}
        </div>
        <BottomPanel
          panel={panel}
          running={running}
          problemCount={problems.length}
          spellCount={mergedTotalCount}
          returnFocusTo={panelToggle}
          aside={<TtsState reach={reach} />}
          narration={
            <div className="flex h-full min-h-0 flex-col gap-2">
              {job ? (
                <NarrationJobLine
                  job={job}
                  chapterTitle={job.chapterId ? chapterById.get(job.chapterId)?.title : undefined}
                  outdated={status.outdated.length}
                  remaining={status.remaining.length}
                  busy={act.busy !== ''}
                  blocked={blocked}
                  onPause={() => void act.pause()}
                  onResume={() => runPrimary('resume')}
                />
              ) : null}
              {running ? <NarratingNow events={jobEvents} /> : null}
              <Console
                entries={log.shown}
                empty={allEvents.length === 0}
                filters={log.filters}
                onFilters={log.setFilters}
                onCopy={log.copy}
                copied={log.copied}
                onClear={() => void run(consoleApi.clear, () => {})}
                visible={consoleVisible}
                run={studioRun}
                chapterTarget={chapterTarget}
              />
            </div>
          }
          problems={<ProblemsList problems={problems} onOpen={(chapterId) => openChapter('chapter', chapterId)} />}
          spellcheck={
            <SpellCheckPanel
              language={data.language}
              hasScanned={spell.summary !== null || proofread.issues.length > 0}
              truncated={spell.summary?.truncated}
              totalCount={mergedVisibleIssues.length}
              groups={mergedGroups}
              scanning={spell.scanning}
              applying={spell.applying}
              error={spell.error}
              filter={spell.filter}
              includeExcluded={spell.includeExcluded}
              allowEnglish={spell.allowEnglish}
              onScanBook={() => void spell.scanBook()}
              onFilterChange={spell.setFilter}
              onIncludeExcludedChange={(next) => {
                spell.setIncludeExcluded(next);
                if (spell.summary !== null) void spell.scanBook({ includeExcluded: next });
              }}
              onAllowEnglishChange={(next) => {
                void spell.setAllowEnglish(next).then((ok) => {
                  if (ok && spell.summary !== null) void spell.scanBook();
                });
              }}
              onJump={jumpToSpellIssue}
              onAccept={(issue) => void acceptSpellIssue(issue)}
              onAcceptAllChapter={(chapterId, chapterIssues) => void acceptAllSpellChapter(chapterId, chapterIssues)}
              onIgnore={spell.ignoreIssue}
              onAddBookWord={(word) => {
                void spell.addBookWord(word);
                proofread.removeDictWord(word);
              }}
              onAddStudioWord={(word) => {
                void spell.addStudioWord(word);
                proofread.removeDictWord(word);
              }}
              proofread={{
                hasChapter: Boolean(cid),
                configured: proofread.configured,
                model: proofread.model,
                running: proofread.running,
                force: proofread.force,
                batch: proofread.batch,
                error: proofread.error,
                unconfiguredHint: proofread.unconfiguredHint,
                onForceChange: proofread.setForce,
                onStart: () => void proofread.start(),
                onCancel: () => void proofread.cancel(),
                onDismiss: (issue) => void proofread.dismiss(issue),
              }}
            />
          }
        />
      </div>
      {/* Outside the panel, which is hidden when closed: a new error is heard either way. */}
      <p aria-live="polite" data-testid="console-announcer" className="sr-only">
        <span key={log.announced}>{log.announce}</span>
      </p>
      {panel.open ? null : (
        <PanelLine
          latest={latestActivity(events, job)}
          problems={problems.length}
          errors={log.unread}
          tts={reach}
          shortcut={`${modifierName()}+J`}
          onOpen={() => panel.setOpen(true)}
          onShowNarration={() => panel.show('narration')}
          onShowProblems={() => panel.show('problems')}
          toggleRef={panelToggle}
        />
      )}
      {toDelete && chapterById.has(toDelete) ? (
        <ConfirmDialog
          title={t`Delete “${chapterById.get(toDelete)?.title}”?`}
          confirmLabel={t`Delete Chapter`}
          onCancel={() => setToDelete(null)}
          onConfirm={() => void deleteChapter(toDelete)}
          alternative={
            publishedNowhere(toDelete)
              ? undefined
              : {
                  label: <Trans>Leave out instead</Trans>,
                  onSelect: () => {
                    setToDelete(null);
                    void setChoice([toDelete], 'leaveOut');
                  },
                }
          }
        >
          <Trans>Its text and audio are removed. This cannot be undone. To keep it in Studio without narrating or publishing it, set it to Leave out instead.</Trans>
          {pendingSaver(id, toDelete) ? (
            <>
              {' '}
              <Trans>The text you typed is not saved yet and is lost too.</Trans>
            </>
          ) : null}
        </ConfirmDialog>
      ) : null}
      {toClear && files ? <ClearDialog request={toClear} storage={files} onConfirm={() => confirmClear(toClear)} onCancel={() => setToClear(null)} /> : null}
      {leaving ? (
        <ConfirmDialog
          title={<Trans>Leave this chapter before it is saved?</Trans>}
          confirmLabel={<Trans>Leave</Trans>}
          onConfirm={() => {
            setLeaving(null);
            leaving.go();
          }}
          onCancel={() => setLeaving(null)}
        >
          <Trans>The text you typed is not saved. Studio keeps it while this page is open; reloading or closing the tab loses it.</Trans>
        </ConfirmDialog>
      ) : null}
      {drawer.asking ? (
        <ConfirmDialog title={<Trans>Discard unsaved book details?</Trans>} confirmLabel={<Trans>Discard</Trans>} onConfirm={drawer.close} onCancel={drawer.keepOpen}>
          <Trans>The changes you made to the book details are not saved.</Trans>
        </ConfirmDialog>
      ) : null}
      {splitOpen ? (
        <SplitBookDialog
          book={data}
          hasAudio={states ? states.some((c) => hasAudio(c)) : false}
          onSubmit={async (req) => (await booksApi.splitBook(id, req)).books}
          onClose={() => setSplitOpen(false)}
        />
      ) : null}
      {markdownRoundTrip.dialog ? (
        <ReplaceMarkdownDialog
          chapterTitle={markdownRoundTrip.dialog.chapterTitle}
          markdown={markdownRoundTrip.markdown}
          onMarkdownChange={markdownRoundTrip.setMarkdown}
          preview={markdownRoundTrip.preview}
          previewedMarkdown={markdownRoundTrip.previewedMarkdown}
          previewing={markdownRoundTrip.previewing}
          onPreview={() => void markdownRoundTrip.previewNow()}
          showUnchanged={markdownRoundTrip.showUnchanged}
          onShowUnchangedChange={markdownRoundTrip.setShowUnchanged}
          applying={markdownRoundTrip.applying}
          error={markdownRoundTrip.error}
          sessionExpired={markdownRoundTrip.sessionExpired}
          conflict={markdownRoundTrip.conflict}
          onResolveConflict={() => void markdownRoundTrip.resolveConflict()}
          onApply={() => void markdownRoundTrip.apply()}
          onClose={markdownRoundTrip.closeReplace}
        />
      ) : null}
    </div>
  );
}

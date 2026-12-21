import { useCallback, useMemo, useRef, useState } from 'react';
import { useLingui } from '@lingui/react/macro';
import { Link, Outlet, useOutlet, useParams } from 'react-router-dom';
import { Plural, Trans } from '@lingui/react/macro';
import { booksApi, type ChapterStat, type MetadataInput } from '../api/books';
import { BookMetadataForm } from '../components/BookMetadataForm';
import { ChapterList } from '../components/ChapterList';
import { narrationApi, remainingChapters } from '../api/narration';
import { NarrationControls } from '../components/NarrationControls';
import { NarrationStorage } from '../components/NarrationStorage';
import { NarrationFeed } from '../components/NarrationFeed';
import { BottomPanel } from '../components/BottomPanel';
import { ProblemsList } from '../components/ProblemsList';
import { StatusBar, type TtsReach } from '../components/StatusBar';
import { useStudioEvents } from '../lib/studioEvents';
import { GapPanel } from '../components/GapPanel';
import { useGapReview } from '../hooks/useGapReview';
import { CoverEditor } from '../components/CoverEditor';
import { PublishPanel } from '../components/PublishPanel';
import { ExportPanel } from '../components/ExportPanel';
import { Inspector } from '../components/Inspector';
import { EditorTabs } from '../components/EditorTabs';
import { useEditorTabs } from '../hooks/useEditorTabs';
import { useInspectorTab } from '../hooks/useInspectorTab';
import { visibleChapters } from '../lib/chapterFilter';
import { buildProblems } from '../lib/problems';
import { modifierName } from '../lib/platform';
import { useAppInfo } from '../hooks/useAppInfo';
import { useElementHeight } from '../hooks/useElementHeight';
import { usePanelLayout, usePanelShortcut } from '../hooks/usePanelLayout';
import { useTtsStatus } from '../hooks/useTtsStatus';
import type { WorkspaceContext } from '../components/workspaceContext';
import { useBook } from '../hooks/useBooks';
import { useNarration } from '../hooks/useNarration';
import { useNarrationStorage } from '../hooks/useNarrationStorage';
import { useOnJobEnd } from '../hooks/useOnJobEnd';
import { useClearAudio } from '../hooks/useClearAudio';

/** Keyed by Book so a different Book never inherits the previous Book's tabs and panels. */
export function BookPage() {
  const { id = '' } = useParams();
  return <BookWorkspace key={id} id={id} />;
}

function BookWorkspace({ id }: { id: string }) {
  const book = useBook(id);
  const narration = useNarration(id);
  const { events } = useStudioEvents();
  const narrationInfo = narration.status === 'ready' ? narration.data : null;
  // Changes when a narration job starts or ends, so Export and Publish ask for their checks again. It does
  // not change per finished Chapter: each check reads every Chapter, so that would be quadratic.
  const narrationKey = narrationInfo?.job?.state ?? '';
  const byChapter = narrationInfo ? Object.fromEntries(narrationInfo.chapters.map((c) => [c.id, c])) : undefined;
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [saved, setSaved] = useState(false);
  // The voice and speed picked in the Narration tab while they differ from the saved ones.
  const [pick, setPick] = useState<{ voice: string; speed: number } | null>(null);
  const [storageTick, setStorageTick] = useState(0);
  const [starting, setStarting] = useState(false);
  const [pausing, setPausing] = useState(false);
  const [query, setQuery] = useState('');
  const [showGaps, setShowGaps] = useState(false);
  const outlet = useOutlet();
  const { cid } = useParams();
  const { t } = useLingui();
  const bookChapters = book.status === 'ready' ? book.data.chapters : null;
  const tabs = useEditorTabs(id, bookChapters);
  const [inspectorTab, setInspectorTab] = useInspectorTab(id);
  const chapterById = useMemo(() => new Map((bookChapters ?? []).map((c) => [c.id, c])), [bookChapters]);
  const review = useGapReview({
    bookId: id,
    chapters: book.status === 'ready' ? book.data.chapters : [],
    onChanged: () => {
      book.reload();
      narration.reload();
    },
    onError: setError,
  });
  const headings = new Map(review.preview.map((i) => [i.id, i.cuts.length]));
  const tts = useTtsStatus(book.status === 'ready' ? book.data.language : null);
  const appInfo = useAppInfo();
  const [columnRef, columnHeight] = useElementHeight();
  const panel = usePanelLayout(id, columnHeight);
  usePanelShortcut(panel.toggle);
  const panelToggle = useRef<HTMLButtonElement>(null);
  const narrationChapters = narrationInfo?.chapters ?? null;
  const problems = useMemo(() => buildProblems({ chapters: bookChapters ?? [], narration: narrationChapters, gaps: review.gaps }), [bookChapters, narrationChapters, review.gaps]);
  const jobRunning = narrationInfo?.job?.state === 'running';
  const jobPaused = remainingChapters(narrationInfo?.job ?? null).length > 0;
  const storage = useNarrationStorage(id, `${narrationInfo?.job?.state ?? ''}:${storageTick}`);
  // A job that ends may have changed what the Book shows (the voice select must match the server).
  const { reload: reloadBook } = book;
  useOnJobEnd(jobRunning, reloadBook);
  const reloadNarration = narration.reload;
  const afterClear = useCallback(() => {
    reloadBook();
    reloadNarration();
    setStorageTick((n) => n + 1);
  }, [reloadBook, reloadNarration]);
  const clearing = useClearAudio({ bookId: id, onChanged: afterClear, onError: setError });
  const ttsReach: TtsReach = tts.status === 'ready' ? (tts.data.reachable ? 'reachable' : 'unreachable') : tts.status === 'error' ? 'unreachable' : 'checking';

  async function run(action: () => Promise<unknown>) {
    setError('');
    try {
      await action();
      book.reload();
      return true;
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      return false;
    }
  }

  async function saveMeta(meta: MetadataInput) {
    setSaving(true);
    setSaved(false);
    setSaved(await run(() => booksApi.updateMetadata(id, meta)));
    setSaving(false);
  }

  async function narrateChapters(ids: string[], replace: boolean) {
    setError('');
    setStarting(true);
    let ok = true;
    try {
      // A voice or speed picked but not saved yet is saved first, like Narrate all does.
      if (pick) {
        await narrationApi.setVoice(id, pick.voice, pick.speed);
        book.reload();
      }
      await narrationApi.start(id, ids, replace);
    } catch (err) {
      ok = false;
      setError(err instanceof Error ? err.message : String(err));
    }
    narration.reload();
    setStarting(false);
    return ok;
  }

  // The status bar moves focus to the panel toggle once the job's buttons are gone; a failed pause leaves them, and focus, in place.
  async function pauseFromStatusBar() {
    setError('');
    setPausing(true);
    try {
      await narrationApi.cancel(id);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
    narration.reload();
    setPausing(false);
  }

  const toggle = (c: ChapterStat) => run(() => booksApi.updateChapter(id, c.id, { excluded: !c.excluded }));

  if (book.status === 'loading') {
    return (
      <p role="status" className="p-6 text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }
  if (book.status === 'error') {
    return (
      <p role="alert" className="p-6 text-error">
        {book.message}
      </p>
    );
  }
  const data = book.data;
  const narrateBlocked = !narrationInfo
    ? t`Checking narration status…`
    : starting
      ? t`Starting narration…`
      : !data.voice && !pick?.voice
        ? t`Choose and save a narrator voice first`
        : '';
  const visible = visibleChapters(data.chapters, query, review.onlyGaps ? review.gaps : undefined).length;
  const firstIncluded = data.chapters.find((c) => !c.excluded);
  const context: WorkspaceContext = { reload: () => { book.reload(); narration.reload(); }, pinChapter: tabs.pinChapter };
  const previewTarget = cid ?? firstIncluded?.id;
  return (
    <div className="flex h-full flex-col">
      <header className="flex items-center gap-4 border-b border-surface-high px-6 py-3">
        <Link to="/" className="text-sm text-primary">
          <Trans>← All books</Trans>
        </Link>
        <h2 className="truncate text-lg font-semibold">{data.title}</h2>
        <span className="rounded-md bg-surface-high px-2 py-0.5 text-xs text-on-surface-variant">
          <Plural value={data.chapters.length} one="# chapter" other="# chapters" />
        </span>
        {previewTarget ? (
          <button type="button" onClick={() => tabs.open('preview', previewTarget)} className="ml-auto rounded-lg bg-surface-high px-3 py-1.5 text-sm text-primary">
            <Trans>Preview</Trans>
          </button>
        ) : null}
      </header>
      {error ? (
        <p role="alert" className="px-6 py-2 text-error">
          {error}
        </p>
      ) : null}
      <div className="flex min-h-0 flex-1">
        <section aria-label={t`Chapters`} className="flex w-64 shrink-0 flex-col gap-2 border-r xl:w-[380px] border-surface-high p-3">
          <h3 className="sr-only">
            <Trans>Chapters</Trans>
          </h3>
          <input
            type="search"
            aria-label={t`Search chapters`}
            placeholder={t`Search chapters…`}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            className="min-h-9 rounded-lg bg-surface-high px-3 text-sm"
          />
          <button
            type="button"
            aria-expanded={showGaps}
            onClick={() => {
              // Closing the panel must not leave its "only gaps" filter hiding Chapters with no control to undo it.
              if (showGaps) review.setOnlyGaps(false);
              setShowGaps((v) => !v);
            }}
            className="min-h-9 rounded-lg bg-surface-low px-3 text-left text-sm"
          >
            <Trans>Chapter numbers</Trans>
          </button>
          {showGaps ? (
            <div className="max-h-72 overflow-y-auto">
              <GapPanel
                review={review}
                canUndo={data.undoSplit}
                narrating={narrationInfo?.job?.state === 'running'}
                narration={byChapter}
              />
            </div>
          ) : null}
          <p role="status" className="px-1 text-xs text-outline">
            {visible === data.chapters.length ? <Trans>{visible} chapters</Trans> : <Trans>{visible} of {data.chapters.length} chapters</Trans>}
          </p>
          {visible === 0 ? (
            <p className="px-1 text-sm text-on-surface-variant">
              <Trans>No chapters match.</Trans>
            </p>
          ) : null}
          <ChapterList
            bookId={id}
            chapters={data.chapters}
            currentId={cid}
            onOpenChapter={(chapterId) => tabs.open('chapter', chapterId)}
            onPinChapter={(chapterId) => tabs.open('chapter', chapterId, true)}
            query={query}
            gaps={review.gaps}
            onlyGaps={review.onlyGaps}
            headings={headings}
            splitBusy={review.busy || narrationInfo?.job?.state === 'running'}
            onSplitHeadings={(c) => {
              const item = review.preview.find((i) => i.id === c);
              if (item) void review.applyOne(item);
            }}
            onToggleExcluded={toggle}
            narration={byChapter}
            job={narrationInfo?.job ?? null}
            onNarrate={narrateChapters}
            narrateBlocked={narrateBlocked}
          />
        </section>
        <div ref={columnRef} className="flex min-w-0 flex-1 flex-col">
          <div className={panel.maximized ? 'hidden' : 'flex min-h-0 flex-1 flex-col'}>
          <EditorTabs
            tabs={tabs.tabs}
            activeKey={tabs.activeKey}
            chapters={chapterById}
            onSelect={tabs.select}
            onClose={tabs.close}
            onCloseOthers={tabs.keepOnly}
            onCloseAll={tabs.closeEverything}
            onPin={tabs.pin}
            panelId="editor-panel"
          />
          {tabs.notice ? (
            <p role="status" className="border-b border-surface-high px-6 py-1.5 text-sm text-on-surface-variant">
              <Trans>Every open tab is pinned. Close or unpin one to open another chapter.</Trans>
            </p>
          ) : null}
          <section
            id="editor-panel"
            role={tabs.activeKey ? 'tabpanel' : undefined}
            aria-labelledby={tabs.activeKey ? `editor-tab-${tabs.activeKey}` : undefined}
            className="min-h-0 min-w-[240px] flex-1 overflow-y-auto p-6"
          >
            {outlet ? (
              <Outlet context={context} />
            ) : (
              <p className="text-on-surface-variant">
                <Trans>Select a chapter to read and edit it.</Trans>
              </p>
            )}
          </section>
          </div>
          <BottomPanel
            panel={panel}
            running={jobRunning}
            problemCount={problems.length}
            returnFocusTo={panelToggle}
            narration={
              <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
                <NarrationControls
                  key={`${data.voice}:${data.speed}`}
                  book={data}
                  narration={narrationInfo}
                  tts={tts}
                  onChanged={() => {
                    book.reload();
                    narration.reload();
                    tts.reload();
                  }}
                  onPickChange={setPick}
                />
                <NarrationStorage
                  bookId={id}
                  storage={storage.status === 'ready' ? storage.data : null}
                  running={jobRunning}
                  paused={jobPaused}
                  busy={clearing.busy}
                  onClearAudio={async () => void (await clearing.clearAudio())}
                  onClearCache={async () => void (await clearing.clearCache())}
                />
                <div className="border-t border-surface-high pt-3">
                  <NarrationFeed events={events.filter((e) => e.bookId === id)} onClear={() => void narrationApi.clearFeed().catch((err: unknown) => setError(err instanceof Error ? err.message : String(err)))} />
                </div>
              </div>
            }
            problems={<ProblemsList problems={problems} onOpen={(chapterId) => tabs.open('chapter', chapterId)} />}
          />
        </div>
        <aside aria-label={t`Book settings`} className="w-64 shrink-0 border-l xl:w-[360px] border-surface-high">
          <Inspector
            tab={inspectorTab}
            onTab={setInspectorTab}
            metadata={
              <>
                <CoverEditor book={data} onChanged={book.reload} onError={setError} />
                <BookMetadataForm key={`${data.title}|${data.author}|${data.language}|${JSON.stringify(data.contributors)}|${data.credits}`} book={data} saving={saving} onSave={saveMeta} />
                {saved ? (
                  <p role="status" className="text-sm text-on-surface-variant">
                    <Trans>Saved.</Trans>
                  </p>
                ) : null}
              </>
            }
            publish={<PublishPanel key={data.updatedAt} bookId={id} refreshKey={narrationKey} />}
            exportPanel={<ExportPanel bookId={id} refreshKey={`${data.updatedAt}:${narrationKey}`} />}
          />
        </aside>
      </div>
      <StatusBar
        studio={appInfo.status}
        tts={ttsReach}
        job={jobRunning && narrationInfo?.job?.plan ? { done: narrationInfo.job.finished?.length ?? 0, total: narrationInfo.job.plan.length } : null}
        onShowNarration={() => panel.show('narration')}
        onPause={() => void pauseFromStatusBar()}
        pausing={pausing}
        problems={problems.length}
        onShowProblems={() => panel.show('problems')}
        shortcut={`${modifierName()}+J`}
        panelOpen={panel.open}
        onTogglePanel={panel.toggle}
        toggleRef={panelToggle}
      />
    </div>
  );
}

import { useCallback, useMemo, useState } from 'react';
import { useLocation, useNavigate, useOutletContext, useParams } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import { booksApi } from '../api/books';
import { ChapterToolbar } from '../components/ChapterToolbar';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { ChapterAudio } from '../components/ChapterAudio';
import { useClearAudio } from '../hooks/useClearAudio';
import { useNarrationStorage } from '../hooks/useNarrationStorage';
import { ParagraphList } from '../components/ParagraphList';
import { useBook, useChapter } from '../hooks/useBooks';
import { compileSearch, findMatches, rememberPattern, rememberedPattern } from '../lib/chapterSearch';
import { useNarration } from '../hooks/useNarration';
import type { WorkspaceContext } from '../components/workspaceContext';

/** Keyed by chapter so navigating between chapters never shows or edits the previous one's state. */
export function ChapterPage() {
  const { id = '', cid = '' } = useParams();
  return <ChapterEditor key={`${id}/${cid}`} id={id} cid={cid} />;
}

function ChapterEditor({ id, cid }: { id: string; cid: string }) {
  const { t } = useLingui();
  const workspace = useOutletContext<WorkspaceContext | undefined>();
  const chapter = useChapter(id, cid);
  const narration = useNarration(id);
  const jobState = narration.status === 'ready' ? (narration.data.job?.state ?? '') : '';
  const [storageTick, setStorageTick] = useState(0);
  const storage = useNarrationStorage(id, `${jobState}:${storageTick}`);
  const navigate = useNavigate();
  const [error, setError] = useState('');
  const { reload: reloadNarration } = narration;
  const reloadWorkspace = workspace?.reload;
  const afterClear = useCallback(() => {
    reloadNarration();
    reloadWorkspace?.();
    setStorageTick((n) => n + 1);
  }, [reloadNarration, reloadWorkspace]);
  const clearing = useClearAudio({ bookId: id, onChanged: afterClear, onError: setError });
  const [title, setTitle] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [revision, setRevision] = useState(0);
  const book = useBook(id);
  const location = useLocation();
  const notice = (location.state as { notice?: string } | null)?.notice ?? '';
  const [pattern, setPatternState] = useState(() => rememberedPattern(id));
  const [step, setStep] = useState(0);
  const [confirmSplit, setConfirmSplit] = useState(false);
  const search = useMemo(() => compileSearch(pattern), [pattern]);
  const paragraphs = chapter.status === 'ready' ? chapter.data.paragraphs : null;
  const matches = useMemo(() => (paragraphs ? findMatches(paragraphs, search.re) : []), [paragraphs, search]);
  const current = matches.length ? ((step % matches.length) + matches.length) % matches.length : -1;
  const splittable = matches.filter((i) => i > 0).length;
  const chapters = book.status === 'ready' ? book.data.chapters : [];
  const position = chapters.findIndex((c) => c.id === cid);

  function setPattern(value: string) {
    setPatternState(value);
    setStep(0);
    rememberPattern(id, value);
  }

  async function run(action: () => Promise<unknown>) {
    if (busy) return false;
    setBusy(true);
    setError('');
    try {
      await action();
      setRevision((n) => n + 1);
      workspace?.reload();
      workspace?.pinChapter(cid);
      return true;
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      return false;
    } finally {
      setBusy(false);
    }
  }

  if (chapter.status === 'loading') {
    return (
      <p role="status" className="text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }
  if (chapter.status === 'error') {
    return (
      <p role="alert" className="text-error">
        {chapter.message}
      </p>
    );
  }
  const data = chapter.data;
  const back = `/books/${id}`;

  async function rename() {
    if (title === null) return;
    if (await run(() => booksApi.updateChapter(id, cid, { title }))) {
      setTitle(null);
      chapter.reload();
    }
  }

  return (
    <div className="grid gap-6">
      <ChapterToolbar
        bookId={id}
        chapterId={cid}
        previous={position > 0 ? chapters[position - 1] : undefined}
        next={position >= 0 ? chapters[position + 1] : undefined}
        pattern={pattern}
        onPattern={setPattern}
        patternError={search.error}
        matchCount={matches.length}
        current={current}
        onStep={(d) => setStep(current < 0 ? 0 : current + d)}
        splittable={splittable}
        busy={busy}
        onSplitAll={() => setConfirmSplit(true)}
      />
      {notice ? (
        <p role="status" className="text-sm text-on-surface-variant">
          {notice}
        </p>
      ) : null}
      <div className="flex flex-wrap items-center gap-3">
        <input
          aria-label={t`Chapter title`}
          value={title ?? data.title}
          onChange={(e) => setTitle(e.target.value)}
          className="min-h-11 w-full min-w-0 rounded-xl bg-surface-high px-3 text-lg font-semibold"
        />
        {title !== null && title !== data.title ? (
          <button type="button" onClick={rename} className="min-h-11 rounded-full bg-accent px-4 text-sm font-semibold text-on-primary">
            <Trans>Rename</Trans>
          </button>
        ) : null}
        <label className="flex min-h-11 items-center gap-2 text-sm">
          <input
            type="checkbox"
            className="size-5"
            checked={!data.excluded}
            onChange={async () => {
              if (await run(() => booksApi.updateChapter(id, cid, { excluded: !data.excluded }))) chapter.reload();
            }}
          />
          <Trans>Include</Trans>
        </label>
        <button
          type="button"
          disabled={busy}
          className="min-h-11 rounded-full px-4 text-sm disabled:opacity-50"
          onClick={async () => {
            if (await run(() => booksApi.mergeNext(id, cid))) chapter.reload();
          }}
        >
          <Trans>Merge with next chapter</Trans>
        </button>
      </div>
      {error ? (
        <p role="alert" className="text-error">
          {error}
        </p>
      ) : null}
      <ChapterAudio
        bookId={id}
        chapterId={cid}
        status={narration.status === 'ready' ? narration.data.chapters.find((c) => c.id === cid) : undefined}
        storage={storage.status === 'ready' ? storage.data.chapters[cid] : undefined}
        running={jobState === 'running'}
        onClear={() => clearing.clearChapter(cid)}
      />
      <ParagraphList
        key={revision}
        busy={busy}
        search={search.re}
        activeParagraph={current >= 0 ? matches[current] : null}
        paragraphs={data.paragraphs}
        onEdit={async (i, text) => {
          if (await run(() => booksApi.editParagraph(id, cid, i, text))) chapter.reload();
        }}
        onDelete={async (i) => {
          if (await run(() => booksApi.deleteParagraph(id, cid, i))) chapter.reload();
        }}
        onSplit={async (i) => {
          let newId = '';
          if (await run(async () => (newId = (await booksApi.split(id, cid, i)).id))) {
            navigate(`${back}/chapters/${newId}`);
            window.scrollTo?.(0, 0);
          }
        }}
      />
      {confirmSplit ? (
        <ConfirmDialog
          title={t`Split this chapter?`}
          confirmLabel={t`Split`}
          onCancel={() => setConfirmSplit(false)}
          onConfirm={async () => {
            setConfirmSplit(false);
            let created: { id: string }[] = [];
            let skipped = 0;
            const ok = await run(async () => {
              const r = await booksApi.splitMany(id, cid, matches.filter((i) => i > 0));
              created = r.created;
              skipped = r.skipped;
            });
            if (ok && created.length) {
              const notice = skipped > 0 ? t`Created ${created.length} chapters, skipped ${skipped}.` : t`Created ${created.length} chapters.`;
              navigate(`${back}/chapters/${created[0].id}`, { state: { notice } });
              window.scrollTo?.(0, 0);
            }
          }}
        >
          <Trans>This creates up to {splittable} new chapters, each starting at a matching paragraph. Matching text becomes the chapter title.</Trans>
        </ConfirmDialog>
      ) : null}
    </div>
  );
}

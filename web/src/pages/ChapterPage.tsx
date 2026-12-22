import { useEffect, useRef, useState } from 'react';
import { useLocation, useNavigate, useOutletContext, useParams } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import { booksApi } from '../api/books';
import { ChapterPlayer } from '../components/ChapterPlayer';
import { ChapterToolbar } from '../components/ChapterToolbar';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { FindRow } from '../components/FindRow';
import { ParagraphList } from '../components/ParagraphList';
import type { WorkspaceContext } from '../components/workspaceContext';
import { useChapter } from '../hooks/useBooks';
import { useChapterFind } from '../hooks/useChapterFind';
import { useKeepPlace } from '../hooks/useKeepPlace';
import { hasAudio } from '../lib/narrationState';
import { modifierName } from '../lib/platform';

/** Keyed by chapter so navigating between chapters never shows or edits the previous one's state. */
export function ChapterPage() {
  const { id = '', cid = '' } = useParams();
  return <ChapterEditor key={`${id}/${cid}`} id={id} cid={cid} />;
}

function ChapterEditor({ id, cid }: { id: string; cid: string }) {
  const { t } = useLingui();
  const workspace = useOutletContext<WorkspaceContext>();
  const chapter = useChapter(id, cid);
  const navigate = useNavigate();
  const location = useLocation();
  const { notice = '', arrived = false } = (location.state as { notice?: string; arrived?: boolean } | null) ?? {};
  const [error, setError] = useState('');
  const [title, setTitle] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [edits, setEdits] = useState(0);
  const [confirmSplit, setConfirmSplit] = useState(false);
  const [confirmDetails, setConfirmDetails] = useState(false);
  const find = useChapterFind(id, chapter.status === 'ready' ? chapter.data.paragraphs : null);

  const text = useRef<HTMLDivElement>(null);
  const keepPlace = useKeepPlace({ text, paragraphs: chapter.status === 'ready' ? chapter.data.paragraphs : null, busy, arrived });

  // A merge, a split or an undo from the list changed Chapter texts: show the new one.
  const { reload } = chapter;
  const { revision } = workspace;
  const seen = useRef(revision);
  useEffect(() => {
    if (seen.current === revision) return;
    seen.current = revision;
    reload();
  }, [revision, reload]);

  /** Runs a change to this Chapter, then loads the Chapter and the workspace again. `sameText` keeps an open paragraph editor. */
  async function run(action: () => Promise<unknown>, sameText = false) {
    if (busy) return false;
    setBusy(true);
    setError('');
    try {
      await action();
      if (!sameText) setEdits((n) => n + 1);
      reload();
      workspace.reload();
      workspace.pinChapter(cid);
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
      <p role="status" className="p-6 text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }
  if (chapter.status === 'error') {
    return (
      <p role="alert" className="p-6 text-error">
        {chapter.message === 'not found' ? <Trans>This chapter no longer exists.</Trans> : chapter.message}
      </p>
    );
  }
  const data = chapter.data;
  const status = workspace.statusOf(cid);
  const audio = hasAudio(status);
  const introduction = data.kind === 'introduction';
  const splittable = introduction ? 0 : find.cuts.length;

  /** Makes the Introduction follow the Book details again, which replaces its title and text. */
  async function writeFromDetails() {
    setConfirmDetails(false);
    // The button that asked goes away with the hand-written text.
    text.current?.focus({ preventScroll: true });
    if (await run(() => booksApi.addIntroduction(id, workspace.voiceName))) setTitle(null);
  }

  async function rename() {
    if (title === null || title === data.title) return;
    if (await run(() => booksApi.updateChapter(id, cid, { title }), true)) setTitle(null);
  }

  async function splitAll() {
    setConfirmSplit(false);
    let created: { id: string }[] = [];
    let skipped = 0;
    const ok = await run(async () => {
      const r = await booksApi.splitMany(id, cid, find.cuts);
      created = r.created;
      skipped = r.skipped;
    });
    if (!ok || created.length === 0) return;
    const text = skipped > 0 ? t`Created ${created.length} chapters, skipped ${skipped}.` : t`Created ${created.length} chapters.`;
    navigate(`/books/${id}/chapters/${created[0].id}`, { state: { notice: text, arrived: true } });
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      <ChapterToolbar
        excluded={workspace.isExcluded(cid)}
        again={audio}
        blocked={workspace.blocked}
        onNarrate={() => workspace.narrate([cid])}
        findOpen={find.open}
        onFind={find.open ? find.close : find.show}
        findButton={find.button}
        menu={() => workspace.chapterMenu(cid)}
        shortcut={`${modifierName()}+F`}
      />
      {find.open ? (
        <FindRow
          pattern={find.pattern}
          onPattern={find.setPattern}
          patternError={find.error}
          matchCount={find.matches.length}
          current={find.current}
          onStep={find.step}
          splittable={splittable}
          busy={busy}
          onSplitAll={() => setConfirmSplit(true)}
          onClose={find.close}
          input={find.input}
        />
      ) : null}
      {/* Focusable, so a click on the text puts the focus in the column and Cmd/Ctrl+F finds in the Chapter. */}
      <div ref={text} tabIndex={-1} data-testid="chapter-text" className="@container min-h-0 flex-1 overflow-y-auto py-6 outline-none">
        <div className="mx-auto grid max-w-[856px] gap-3 @min-[912px]:max-w-[912px]">
          {notice ? (
            <p role="status" className="pl-10 pr-24 @min-[912px]:pl-24 text-sm text-on-surface-variant">
              {notice}
            </p>
          ) : null}
          {error ? (
            <p role="alert" className="pl-10 pr-24 @min-[912px]:pl-24 text-error">
              {error}
            </p>
          ) : null}
          {introduction ? (
            <div className="flex flex-wrap items-center gap-3 pl-10 pr-24 text-sm text-on-surface-variant @min-[912px]:pl-24">
              <p>
                {data.edited ? (
                  <Trans>You edited this Introduction, so it no longer follows the Book details.</Trans>
                ) : (
                  <Trans>Studio writes this Introduction from the Book details. Editing it stops that.</Trans>
                )}
              </p>
              {data.edited ? (
                <button type="button" aria-disabled={busy} onClick={() => !busy && setConfirmDetails(true)} className="min-h-9 shrink-0 rounded-lg bg-surface-high px-3 text-primary hover:bg-surface-highest aria-disabled:opacity-50">
                  <Trans>Use Book details</Trans>
                </button>
              ) : null}
            </div>
          ) : null}
          <form
            onSubmit={(e) => {
              e.preventDefault();
              void rename();
            }}
            className="flex items-center gap-3 pl-8 pr-[88px] @min-[912px]:pl-[88px]"
          >
            <input
              aria-label={t`Chapter title`}
              value={title ?? data.title}
              onChange={(e) => setTitle(e.target.value)}
              className="min-h-11 w-full min-w-0 rounded-lg border border-transparent bg-transparent px-2 text-2xl font-semibold hover:border-surface-highest focus:border-primary focus:outline-none"
            />
            {title !== null && title !== data.title ? (
              <button type="submit" disabled={busy} className="min-h-9 shrink-0 rounded-lg bg-accent px-4 text-sm font-semibold text-on-primary disabled:opacity-50">
                <Trans>Rename</Trans>
              </button>
            ) : null}
          </form>
          <ParagraphList
            // A change to the text, or a change from outside that added or removed paragraphs, closes an open editor: its index may be wrong.
            // The Introduction is also rewritten when the Book details change.
            key={`${edits}:${data.paragraphs.length}${introduction ? `:${data.paragraphs.map((p) => p.sentences.map((s) => s.text).join(' ')).join('\n')}` : ''}`}
            noSplit={introduction}
            busy={busy}
            search={find.re}
            activeParagraph={find.active}
            paragraphs={data.paragraphs}
            onEditing={workspace.onEditing}
            onEdit={(i, text) => {
              keepPlace(i);
              void run(() => booksApi.editParagraph(id, cid, i, text));
            }}
            onDelete={(i) => {
              keepPlace(i);
              void run(() => booksApi.deleteParagraph(id, cid, i));
            }}
            onSplit={async (i) => {
              keepPlace(i);
              let newId = '';
              if (await run(async () => (newId = (await booksApi.split(id, cid, i)).id))) navigate(`/books/${id}/chapters/${newId}`, { state: { arrived: true } });
            }}
          />
        </div>
      </div>
      {status && audio ? <ChapterPlayer bookId={id} chapterId={cid} status={status} /> : null}
      {confirmDetails ? (
        <ConfirmDialog title={t`Use the Book details?`} confirmLabel={t`Replace`} onCancel={() => setConfirmDetails(false)} onConfirm={() => void writeFromDetails()}>
          <Trans>The title and the text of the Introduction are written again from the Book details. Your own text is lost.</Trans>
        </ConfirmDialog>
      ) : null}
      {confirmSplit ? (
        <ConfirmDialog title={t`Split this chapter?`} confirmLabel={t`Split`} onCancel={() => setConfirmSplit(false)} onConfirm={() => void splitAll()}>
          <Trans>This creates up to {splittable} new chapters, each starting at a matching paragraph. Matching text becomes the chapter title.</Trans>
        </ConfirmDialog>
      ) : null}
    </div>
  );
}

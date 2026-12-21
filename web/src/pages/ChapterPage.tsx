import { useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import { booksApi } from '../api/books';
import { ChapterAudio } from '../components/ChapterAudio';
import { ParagraphList } from '../components/ParagraphList';
import { useChapter } from '../hooks/useBooks';
import { useNarration } from '../hooks/useNarration';

/** Keyed by chapter so navigating between chapters never shows or edits the previous one's state. */
export function ChapterPage() {
  const { id = '', cid = '' } = useParams();
  return <ChapterEditor key={`${id}/${cid}`} id={id} cid={cid} />;
}

function ChapterEditor({ id, cid }: { id: string; cid: string }) {
  const { t } = useLingui();
  const chapter = useChapter(id, cid);
  const narration = useNarration(id);
  const navigate = useNavigate();
  const [error, setError] = useState('');
  const [title, setTitle] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [revision, setRevision] = useState(0);

  async function run(action: () => Promise<unknown>) {
    if (busy) return false;
    setBusy(true);
    setError('');
    try {
      await action();
      setRevision((n) => n + 1);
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
      <Link to={back} className="text-sm text-primary">
        <Trans>← Back to book</Trans>
      </Link>
      <div className="flex flex-wrap items-center gap-3">
        <input
          aria-label={t`Chapter title`}
          value={title ?? data.title}
          onChange={(e) => setTitle(e.target.value)}
          className="min-h-11 min-w-0 flex-1 rounded-xl bg-surface-high px-3 text-lg font-semibold"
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
      />
      <ParagraphList
        key={revision}
        busy={busy}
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
    </div>
  );
}

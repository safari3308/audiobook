import { useState } from 'react';
import { useLingui } from '@lingui/react/macro';
import { Link, useParams } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';
import { booksApi, type ChapterStat } from '../api/books';
import { BookMetadataForm } from '../components/BookMetadataForm';
import { ChapterList } from '../components/ChapterList';
import { narrationApi } from '../api/narration';
import { NarrationPanel } from '../components/NarrationPanel';
import { GapPanel } from '../components/GapPanel';
import { useGapReview } from '../hooks/useGapReview';
import { CoverEditor } from '../components/CoverEditor';
import { PublishPanel } from '../components/PublishPanel';
import { useBook } from '../hooks/useBooks';
import { useNarration } from '../hooks/useNarration';

export function BookPage() {
  const { id = '' } = useParams();
  const book = useBook(id);
  const narration = useNarration(id);
  const narrationInfo = narration.status === 'ready' ? narration.data : null;
  const byChapter = narrationInfo ? Object.fromEntries(narrationInfo.chapters.map((c) => [c.id, c])) : undefined;
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [saved, setSaved] = useState(false);
  const [voiceDirty, setVoiceDirty] = useState(false);
  const [starting, setStarting] = useState(false);
  const { t } = useLingui();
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

  async function saveMeta(meta: { title: string; author: string; language: string }) {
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
      await narrationApi.start(id, ids, replace);
    } catch (err) {
      ok = false;
      setError(err instanceof Error ? err.message : String(err));
    }
    narration.reload();
    setStarting(false);
    return ok;
  }

  const toggle = (c: ChapterStat) => run(() => booksApi.updateChapter(id, c.id, { excluded: !c.excluded }));

  if (book.status === 'loading') {
    return (
      <p role="status" className="text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }
  if (book.status === 'error') {
    return (
      <p role="alert" className="text-error">
        {book.message}
      </p>
    );
  }
  const data = book.data;
  return (
    <div className="grid gap-6">
      <Link to="/" className="text-sm text-primary">
        <Trans>← All books</Trans>
      </Link>
      <h2 className="text-xl font-semibold">{data.title}</h2>
      {error ? (
        <p role="alert" className="text-error">
          {error}
        </p>
      ) : null}
      <CoverEditor book={data} onChanged={book.reload} onError={setError} />
      <BookMetadataForm key={`${data.title}|${data.author}|${data.language}`} book={data} saving={saving} onSave={saveMeta} />
      {saved ? (
        <p role="status" className="text-sm text-on-surface-variant">
          <Trans>Saved.</Trans>
        </p>
      ) : null}
      <NarrationPanel
        key={`${data.voice}:${data.speed}`}
        book={data}
        narration={narrationInfo}
        onChanged={() => {
          book.reload();
          narration.reload();
        }}
        onDirtyChange={setVoiceDirty}
      />
      <PublishPanel key={data.updatedAt} bookId={id} />
      <section className="grid gap-3">
        <h3 className="font-semibold">
          <Trans>Chapters</Trans>
        </h3>
        <GapPanel
          review={review}
          canUndo={data.undoSplit}
          narrating={narrationInfo?.job?.state === 'running'}
          narration={byChapter}
        />
        <ChapterList
          bookId={id}
          chapters={data.chapters}
          gaps={review.gaps}
          onlyGaps={review.onlyGaps}
          headings={headings}
          splitBusy={review.busy || narrationInfo?.job?.state === 'running'}
          onSplitHeadings={(cid) => {
            const item = review.preview.find((i) => i.id === cid);
            if (item) void review.applyOne(item);
          }}
          onToggleExcluded={toggle}
          narration={byChapter}
          job={narrationInfo?.job ?? null}
          onNarrate={narrateChapters}
          narrateBlocked={
            !narrationInfo
              ? t`Checking narration status…`
              : starting
                ? t`Starting narration…`
                : !data.voice
                  ? t`Choose and save a narrator voice first`
                  : voiceDirty
                    ? t`Save the voice first`
                    : ''
          }
        />
      </section>
    </div>
  );
}

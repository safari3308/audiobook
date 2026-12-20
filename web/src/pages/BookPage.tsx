import { useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';
import { booksApi, type ChapterStat } from '../api/books';
import { BookMetadataForm } from '../components/BookMetadataForm';
import { ChapterList } from '../components/ChapterList';
import { useBook } from '../hooks/useBooks';

export function BookPage() {
  const { id = '' } = useParams();
  const book = useBook(id);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [saved, setSaved] = useState(false);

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
      <BookMetadataForm key={data.updatedAt} book={data} saving={saving} onSave={saveMeta} />
      {saved ? (
        <p role="status" className="text-sm text-on-surface-variant">
          <Trans>Saved.</Trans>
        </p>
      ) : null}
      <section className="grid gap-3">
        <h3 className="font-semibold">
          <Trans>Chapters</Trans>
        </h3>
        <ChapterList bookId={id} chapters={data.chapters} onToggleExcluded={toggle} />
      </section>
    </div>
  );
}

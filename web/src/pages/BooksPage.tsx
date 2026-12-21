import { useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';
import { booksApi, type BookSummary } from '../api/books';
import { BookList } from '../components/BookList';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { ImportDropZone } from '../components/ImportDropZone';
import { useBooks } from '../hooks/useBooks';

export function BooksPage() {
  const books = useBooks();
  const navigate = useNavigate();
  const picker = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [toDelete, setToDelete] = useState<BookSummary | null>(null);

  async function importFile(file: File) {
    setBusy(true);
    setError('');
    try {
      const created = await booksApi.upload(file);
      navigate(`/books/${created.id}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  async function confirmDelete() {
    if (!toDelete) return;
    const id = toDelete.id;
    setToDelete(null);
    try {
      await booksApi.remove(id);
      books.reload();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  return (
    <div className="grid h-full content-start gap-6 overflow-y-auto p-6">
      <div className="flex items-center justify-between">
        <h2 className="text-2xl font-semibold">
          <Trans>Books</Trans>
        </h2>
        <button
          type="button"
          disabled={busy}
          onClick={() => picker.current?.click()}
          className="min-h-9 rounded-lg bg-accent px-4 text-sm font-semibold text-on-primary disabled:opacity-50"
        >
          <Trans>Import book</Trans>
        </button>
      </div>
      <ImportDropZone busy={busy} onFile={importFile} inputRef={picker} />
      {error ? (
        <p role="alert" className="text-error">
          {error}
        </p>
      ) : null}
      {books.status === 'loading' ? (
        <p role="status" className="text-on-surface-variant">
          <Trans>Loading…</Trans>
        </p>
      ) : null}
      {books.status === 'error' ? (
        <p role="alert" className="text-error">
          {books.message}
        </p>
      ) : null}
      {books.status === 'ready' ? <BookList books={books.data} onDelete={setToDelete} /> : null}
      {toDelete ? (
        <ConfirmDialog
          title={<Trans>Delete this book?</Trans>}
          confirmLabel={<Trans>Delete</Trans>}
          onConfirm={confirmDelete}
          onCancel={() => setToDelete(null)}
        >
          <Trans>“{toDelete.title}” and its chapters will be removed from this computer. Hosting is not changed.</Trans>
        </ConfirmDialog>
      ) : null}
    </div>
  );
}

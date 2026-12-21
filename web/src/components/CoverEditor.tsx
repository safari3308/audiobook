import { useState } from 'react';
import { Trans } from '@lingui/react/macro';
import { booksApi, type BookSummary } from '../api/books';
import { ConfirmDialog } from './ConfirmDialog';
import { CoverDialog } from './CoverDialog';

interface Props {
  book: BookSummary;
  /** Called after the cover changed on the server. */
  onChanged: () => void;
  onError: (message: string) => void;
}

/** The book's cover with "Change cover" and "Remove cover". */
export function CoverEditor({ book, onChanged, onError }: Props) {
  const [editing, setEditing] = useState(false);
  const [removing, setRemoving] = useState(false);
  return (
    <section className="flex items-center gap-4">
      {book.hasCover ? (
        <img src={booksApi.coverUrl(book.id, book.updatedAt)} alt="" className="h-36 w-24 rounded-xl bg-surface-high object-cover" />
      ) : (
        <div aria-hidden className="h-36 w-24 rounded-xl bg-surface-high" />
      )}
      <div className="flex flex-wrap gap-2">
        <button type="button" className="min-h-11 rounded-full bg-surface-high px-4 text-sm" onClick={() => setEditing(true)}>
          <Trans>Change cover</Trans>
        </button>
        {book.hasCover ? (
          <button type="button" className="min-h-11 rounded-full px-4 text-sm text-error" onClick={() => setRemoving(true)}>
            <Trans>Remove cover</Trans>
          </button>
        ) : null}
      </div>
      {editing ? (
        <CoverDialog
          onCancel={() => setEditing(false)}
          onSave={async (jpeg) => {
            await booksApi.setCover(book.id, jpeg);
            setEditing(false);
            onChanged();
          }}
        />
      ) : null}
      {removing ? (
        <ConfirmDialog
          title={<Trans>Remove the cover?</Trans>}
          confirmLabel={<Trans>Remove</Trans>}
          onCancel={() => setRemoving(false)}
          onConfirm={async () => {
            setRemoving(false);
            try {
              await booksApi.removeCover(book.id);
              onChanged();
            } catch (err) {
              onError(err instanceof Error ? err.message : String(err));
            }
          }}
        >
          <Trans>The book keeps no cover until you choose a new one. Publish again to update Hosting.</Trans>
        </ConfirmDialog>
      ) : null}
    </section>
  );
}

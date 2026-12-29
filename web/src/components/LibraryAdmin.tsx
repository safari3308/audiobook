import { useRef, useState } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { AdminBook, AdminStorage } from '../api/admin';
import type { AdminLibrary } from '../hooks/useAdminLibrary';
import { formatBytes } from '../lib/formatBytes';
import { ConfirmDialog } from './ConfirmDialog';
import { RemovalFacts } from './RemovalFacts';

// Hosting and its limits count 1 GB as 10^9 bytes.
const size = (bytes: number) => formatBytes(bytes, 1000);

/** The Storages and the published Books of the Admin page, with Delete: Studio's Unpublish, from Hosting. */
export function LibraryAdmin({ storages, books, unanswered, busy, failed, unpublish, retry }: AdminLibrary) {
  const { t } = useLingui();
  const [asked, setAsked] = useState<AdminBook | null>(null);
  const heading = useRef<HTMLHeadingElement>(null);

  /** The row goes away with its button, so the focus moves to the list's heading. */
  async function remove(book: AdminBook) {
    if (await unpublish(book.id)) heading.current?.focus();
  }

  return (
    <>
      {unanswered ? (
        <div className="flex flex-wrap items-center gap-2">
          <p role="alert" className="text-sm text-error">
            <Trans>Could not reach the server.</Trans>
          </p>
          <button type="button" onClick={retry} className="min-h-11 rounded-full bg-surface-high px-4 text-sm">
            <Trans>Try again</Trans>
          </button>
        </div>
      ) : null}

      <section className="grid gap-3">
        <h3 className="font-semibold">
          <Trans>Storages</Trans>
        </h3>
        {storages === null ? (
          unanswered ? null : (
            <p role="status" className="text-sm text-on-surface-variant">
              <Trans>Loading…</Trans>
            </p>
          )
        ) : (
          <ul className="grid gap-3">
            {storages.map((storage) => (
              <StorageRow key={storage.name} storage={storage} />
            ))}
          </ul>
        )}
      </section>

      <section className="grid gap-3">
        <h3 ref={heading} tabIndex={-1} className="font-semibold">
          <Trans>Published books</Trans>
        </h3>
        {failed ? (
          <p role="alert" className="text-sm text-error">
            <Trans>Could not delete the book. Try again.</Trans>
          </p>
        ) : null}
        {books === null ? (
          unanswered ? null : (
            <p role="status" className="text-sm text-on-surface-variant">
              <Trans>Loading…</Trans>
            </p>
          )
        ) : books.length === 0 ? (
          <p className="rounded-xl bg-surface-low p-4 text-sm text-on-surface-variant">
            <Trans>No book is published.</Trans>
          </p>
        ) : (
          <ul className="grid gap-3">
            {books.map((book) => {
              const { title, audioStorage } = book;
              const audio = size(book.audioBytes);
              return (
                <li key={book.id} className="grid gap-2 rounded-xl bg-surface-low p-4 text-sm">
                  <p className="min-w-0 break-words font-medium">{title}</p>
                  <p className="break-words text-on-surface-variant">
                    <Trans>
                      Audio: {audio} in {audioStorage}
                    </Trans>
                  </p>
                  {book.configured ? null : (
                    <p className="text-error">
                      <Trans>This storage is not configured. The audio cannot be played.</Trans>
                    </p>
                  )}
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => setAsked(book)}
                    aria-label={t`Delete ${title}`}
                    className="min-h-11 justify-self-start rounded-full bg-surface-high px-5 text-error disabled:opacity-50"
                  >
                    <Trans>Delete</Trans>
                  </button>
                </li>
              );
            })}
          </ul>
        )}
      </section>

      {asked ? (
        <ConfirmDialog
          title={t`Delete this book?`}
          confirmLabel={t`Delete`}
          onCancel={() => setAsked(null)}
          onConfirm={() => {
            const book = asked;
            setAsked(null);
            void remove(book);
          }}
        >
          <RemovalFacts title={asked.title} frees={asked.frees} />
        </ConfirmDialog>
      ) : null}
    </>
  );
}

function StorageRow({ storage }: { storage: AdminStorage }) {
  const { label, usedBytes, limitBytes } = storage;
  const used = size(usedBytes ?? 0);
  const limit = size(limitBytes);
  const freeing = size(storage.freeingBytes);
  // A screen reader hears that freeing has started and ended, not each size in between.
  const running = storage.freeingBytes > 0 && storage.configured && storage.reachable;
  const [started, setStarted] = useState(false);
  if (running && !started) setStarted(true);
  return (
    <li className="grid gap-1 rounded-xl bg-surface-low p-4 text-sm">
      <p className="flex flex-wrap items-center gap-2">
        <span className="min-w-0 break-words font-medium">{label}</span>
        {storage.main ? (
          <span className="rounded-full bg-surface-highest px-2 py-0.5 text-xs">
            <Trans>Main storage</Trans>
          </span>
        ) : null}
      </p>
      {!storage.configured ? (
        <p className="text-error">
          <Trans>Not configured.</Trans>
        </p>
      ) : !storage.reachable ? (
        <p className="text-error">
          <Trans>It cannot be reached or used right now.</Trans>
        </p>
      ) : !storage.counted ? null : (
        <p className="text-on-surface-variant">
          {usedBytes === null ? (
            <Trans>Used space is not known yet.</Trans>
          ) : limitBytes > 0 ? (
            <Trans>
              {used} of {limit} used
            </Trans>
          ) : (
            <Trans>{used} used, no limit</Trans>
          )}
        </p>
      )}
      {storage.freeingBytes > 0 ? (
        <p className="text-on-surface-variant">
          {!storage.configured ? (
            <Trans>{freeing} of deleted books will be freed when this storage is configured again.</Trans>
          ) : !storage.reachable ? (
            <Trans>{freeing} of deleted books will be freed when this storage can be used again.</Trans>
          ) : (
            <Trans>{freeing} of deleted books is being freed.</Trans>
          )}
        </p>
      ) : null}
      <p role="status" className="sr-only">
        {!started ? null : running ? (
          <Trans>Freeing the space of deleted books in {label}.</Trans>
        ) : storage.freeingBytes === 0 ? (
          <Trans>The space of deleted books in {label} has been freed.</Trans>
        ) : null}
      </p>
    </li>
  );
}

import { useMemo, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import type { SortingState } from '@tanstack/react-table';
import { Search } from 'lucide-react';
import { Plural, Trans, useLingui } from '@lingui/react/macro';
import type { AdminBook } from '../api/admin';
import { useAdminContext } from '../components/adminContext';
import { AdminBooksTable } from '../components/AdminBooksTable';
import { AdminLoadError } from '../components/AdminLoadError';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { MoveReason } from '../components/MoveReason';
import { RemovalFacts } from '../components/RemovalFacts';
import { isActive } from '../hooks/useAudioMoves';
import { useMediaQuery } from '../hooks/useMediaQuery';
import {
  buildStorageFilterOptions,
  defaultMoveDestination,
  movableStorages,
  STORAGE_FILTER_ALL,
  STORAGE_FILTER_UNCONFIGURED,
  type AdminBookSortKey,
} from '../lib/adminBooks';
import { formatBytes } from '../lib/formatBytes';

const DEFAULT_SORT: SortingState = [{ id: 'title', desc: false }];

/** Hosting Admin Books page (`/admin/books`, spec 040 FR-8). */
export function AdminBooksPage() {
  const { t } = useLingui();
  const navigate = useNavigate();
  const { library, moves } = useAdminContext();
  const isDesktop = useMediaQuery('(min-width: 1024px)');
  const headingRef = useRef<HTMLHeadingElement>(null);

  const [search, setSearch] = useState('');
  const [storageFilter, setStorageFilter] = useState(STORAGE_FILTER_ALL);
  const [sorting, setSorting] = useState<SortingState>(DEFAULT_SORT);
  const [picked, setPicked] = useState<string[]>([]);
  const [destination, setDestination] = useState('');
  const [deleteTarget, setDeleteTarget] = useState<AdminBook | null>(null);
  const [moveConfirmBooks, setMoveConfirmBooks] = useState<AdminBook[] | null>(null);

  const { storages, status, books, unanswered, busy, failed, unpublish, retry } = library;
  const libraryNotReady = status !== null && status.state !== 'ready';
  const movable = moves.enabled;

  const movingIds = useMemo(
    () => new Set(moves.moves?.filter(isActive).map((m) => m.book) ?? []),
    [moves.moves],
  );
  const filterOptions = useMemo(() => buildStorageFilterOptions(storages ?? []), [storages]);
  const places = useMemo(() => movableStorages(storages ?? []), [storages]);
  const canMove = movable && places.length > 0;
  const targetStorage = defaultMoveDestination(places, destination);

  const chosen = useMemo(
    () => (books ?? []).filter((b) => b.configured && !movingIds.has(b.id) && picked.includes(b.id)),
    [books, movingIds, picked],
  );

  const activeSortKey = (sorting[0]?.id as AdminBookSortKey | undefined) ?? 'title';

  function handleSortPresetChange(key: AdminBookSortKey) {
    setSorting([{ id: key, desc: key !== 'title' }]);
  }

  function handleToggleOne(bookId: string, checked: boolean) {
    setPicked((prev) => (checked ? (prev.includes(bookId) ? prev : [...prev, bookId]) : prev.filter((id) => id !== bookId)));
  }

  function handleToggleAllVisible(visibleIds: string[], checked: boolean) {
    setPicked((prev) => {
      if (checked) {
        const next = new Set(prev);
        for (const id of visibleIds) next.add(id);
        return Array.from(next);
      }
      const remove = new Set(visibleIds);
      return prev.filter((id) => !remove.has(id));
    });
  }

  async function handleConfirmDelete(book: AdminBook) {
    setDeleteTarget(null);
    if (await unpublish(book.id)) headingRef.current?.focus();
  }

  async function handleConfirmMove(targetBooks: AdminBook[]) {
    if (!targetStorage || targetBooks.length === 0) return;
    setMoveConfirmBooks(null);
    const ids = targetBooks.map((b) => b.id);
    setPicked((prev) => prev.filter((id) => !ids.includes(id)));
    const refusals = await moves.start(ids, targetStorage.name);
    if (refusals.length === 0) {
      void navigate('/admin/moves');
    }
  }

  const moveCount = moveConfirmBooks?.length ?? 0;
  const moveBytes = formatBytes(
    (moveConfirmBooks ?? []).reduce((sum, b) => sum + b.audioBytes, 0),
    1000,
  );

  return (
    <section className="grid gap-4">
      <h3 ref={headingRef} tabIndex={-1} className="sr-only focus:outline-none">
        <Trans>Published books</Trans>
      </h3>

      {unanswered || (moves.enabled && moves.unanswered) ? (
        <AdminLoadError
          onRetry={() => {
            void retry();
            void moves.reload();
          }}
        />
      ) : null}

      {failed ? (
        <p role="alert" className="rounded-xl bg-surface-low p-3 text-sm text-error">
          {failed === 'moving' ? (
            <Trans>The audio of this book is being moved. Cancel the move, or wait until it is done, then delete.</Trans>
          ) : (
            <Trans>Could not delete the book. Try again.</Trans>
          )}
        </p>
      ) : null}

      {moves.refused.length > 0 ? (
        <ul role="alert" className="grid gap-1 rounded-xl bg-surface-low p-3 text-sm text-error">
          {moves.refused.map((r, i) => (
            <li key={r.book ?? i} className="break-words">
              {r.book ? `${books?.find((b) => b.id === r.book)?.title ?? r.book}: ` : null}
              <MoveReason {...r} />
            </li>
          ))}
        </ul>
      ) : null}

      {books === null ? (
        unanswered ? null : libraryNotReady ? (
          <p className="rounded-xl bg-surface-low p-5 text-sm text-on-surface-variant">
            <Trans>The Library is not ready yet.</Trans>
          </p>
        ) : (
          <p role="status" className="text-sm text-on-surface-variant">
            <Trans>Loading…</Trans>
          </p>
        )
      ) : books.length === 0 ? (
        <p className="rounded-xl bg-surface-low p-5 text-sm text-on-surface-variant">
          <Trans>No book is published.</Trans>
        </p>
      ) : (
        <>
          <div className="flex flex-col gap-3 lg:flex-row lg:items-center">
            <label className="relative flex min-w-0 flex-1 items-center">
              <Search size={18} aria-hidden="true" className="pointer-events-none absolute left-3.5 text-on-surface-variant" />
              <input
                type="search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder={t`Search by title…`}
                aria-label={t`Search by title`}
                className="min-h-11 w-full rounded-xl border border-surface-high bg-surface-low pl-10 pr-3 text-sm text-on-surface placeholder:text-on-surface-variant/70 focus:border-accent focus:outline-none"
              />
            </label>

            <div className="grid grid-cols-2 gap-2 sm:flex sm:items-center">
              <select
                value={storageFilter}
                onChange={(e) => setStorageFilter(e.target.value)}
                aria-label={t`Filter by Audio Storage`}
                className="min-h-11 min-w-0 rounded-xl border border-surface-high bg-surface-low px-3 text-sm text-on-surface focus:border-accent focus:outline-none"
              >
                <option value={STORAGE_FILTER_ALL}>{t`All Storages`}</option>
                {filterOptions.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
                <option value={STORAGE_FILTER_UNCONFIGURED}>{t`Unconfigured`}</option>
              </select>

              <select
                value={activeSortKey}
                onChange={(e) => handleSortPresetChange(e.target.value as AdminBookSortKey)}
                aria-label={t`Sort books`}
                className="min-h-11 min-w-0 rounded-xl border border-surface-high bg-surface-low px-3 text-sm text-on-surface focus:border-accent focus:outline-none"
              >
                <option value="title">{t`Sort: Title`}</option>
                <option value="audioBytes">{t`Sort: Audio size`}</option>
                <option value="publishedAt">{t`Sort: Published`}</option>
              </select>
            </div>
          </div>

          <AdminBooksTable
            books={books}
            isDesktop={isDesktop}
            movable={canMove}
            moveStarting={moves.starting}
            movingIds={movingIds}
            selectedIds={picked}
            busy={busy}
            search={search}
            storageFilter={storageFilter}
            sorting={sorting}
            onSortingChange={setSorting}
            onToggleOne={handleToggleOne}
            onToggleAllVisible={handleToggleAllVisible}
            onMoveOne={(book) => {
              if (!targetStorage) return;
              const other = places.find((s) => s.label !== book.audioStorage);
              if (other && targetStorage.label === book.audioStorage) {
                setDestination(other.name);
              }
              setMoveConfirmBooks([book]);
            }}
            onDeleteOne={(book) => setDeleteTarget(book)}
          />

          {canMove && chosen.length > 0 && targetStorage ? (
            <div
              role="region"
              aria-label={t`Bulk actions`}
              className="sticky bottom-[calc(var(--bottom-stack,0px)+0.75rem)] z-20 flex flex-wrap items-center gap-3 rounded-2xl border border-accent/40 bg-surface-high/95 p-3 shadow-lg backdrop-blur"
            >
              <span className="text-sm font-semibold tabular-nums text-on-surface">
                <Plural value={chosen.length} one="# selected" other="# selected" />
              </span>
              <button
                type="button"
                onClick={() => setPicked([])}
                className="min-h-10 rounded-full px-3 text-xs font-medium text-on-surface-variant hover:bg-surface-highest hover:text-on-surface"
              >
                <Trans>Clear</Trans>
              </button>
              <div className="ml-auto flex flex-wrap items-center gap-2">
                <select
                  value={targetStorage.name}
                  onChange={(e) => setDestination(e.target.value)}
                  aria-label={t`Move audio to`}
                  className="min-h-11 min-w-0 rounded-xl border border-surface-highest bg-surface-low px-3 text-sm text-on-surface focus:border-accent focus:outline-none"
                >
                  {places.map((s) => (
                    <option key={s.name} value={s.name}>
                      {s.reachable ? s.label : t`${s.label} (cannot be reached now)`}
                    </option>
                  ))}
                </select>
                <button
                  type="button"
                  disabled={moves.starting}
                  onClick={() => setMoveConfirmBooks(chosen)}
                  className="min-h-11 rounded-full bg-accent px-5 text-sm font-semibold text-on-primary disabled:opacity-50"
                >
                  {moves.starting ? <Trans>Asking…</Trans> : <Trans>Move audio</Trans>}
                </button>
              </div>
            </div>
          ) : null}
        </>
      )}

      {deleteTarget ? (
        <ConfirmDialog
          title={t`Delete this book?`}
          confirmLabel={t`Delete`}
          onCancel={() => setDeleteTarget(null)}
          onConfirm={() => void handleConfirmDelete(deleteTarget)}
        >
          <RemovalFacts title={deleteTarget.title} frees={deleteTarget.frees} />
        </ConfirmDialog>
      ) : null}

      {moveConfirmBooks && targetStorage ? (
        <ConfirmDialog
          title={t`Move the audio?`}
          confirmLabel={t`Move`}
          onCancel={() => setMoveConfirmBooks(null)}
          onConfirm={() => void handleConfirmMove(moveConfirmBooks)}
          detail={
            moveConfirmBooks.length === 1 && places.length > 0 ? (
              <label className="mt-3 grid gap-1 text-sm">
                <span className="text-on-surface-variant">
                  <Trans>Move audio to</Trans>
                </span>
                <select
                  value={targetStorage.name}
                  onChange={(e) => setDestination(e.target.value)}
                  className="min-h-11 w-full min-w-0 rounded-lg bg-surface-low px-3 text-on-surface"
                >
                  {places.map((s) => (
                    <option key={s.name} value={s.name}>
                      {s.reachable ? s.label : t`${s.label} (cannot be reached now)`}
                    </option>
                  ))}
                </select>
              </label>
            ) : null
          }
        >
          <Plural
            value={moveCount}
            one={`The audio of # book (${moveBytes}) moves to ${targetStorage.label}.`}
            other={`The audio of # books (${moveBytes}) moves to ${targetStorage.label}.`}
          />{' '}
          <Trans>Listeners go on listening. The old audio is deleted 24 hours after a book has moved. A slow storage can take hours.</Trans>
        </ConfirmDialog>
      ) : null}
    </section>
  );
}

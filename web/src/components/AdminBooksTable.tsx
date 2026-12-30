import { useEffect, useMemo, useRef, type ReactNode } from 'react';
import {
  columnFilteringFeature,
  createColumnHelper,
  createFilteredRowModel,
  createSortedRowModel,
  filterFn_includesString,
  functionalUpdate,
  globalFilteringFeature,
  rowSortingFeature,
  sortFn_alphanumeric,
  sortFn_basic,
  sortFn_text,
  tableFeatures,
  useTable,
  type ColumnFiltersState,
  type OnChangeFn,
  type SortingState,
} from '@tanstack/react-table';
import { useVirtualizer } from '@tanstack/react-virtual';
import { ArrowDown, ArrowUp, ArrowUpDown, ArrowRightLeft, Trash2 } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { AdminBook } from '../api/admin';
import { matchesStorageFilter } from '../lib/adminBooks';
import { formatBytes } from '../lib/formatBytes';

const ROW_HEIGHT = 56;
const CARD_HEIGHT = 152;
const DESKTOP_GRID_MOVABLE = 'grid-cols-[2.5rem_minmax(12rem,1fr)_minmax(7rem,9.5rem)_6.25rem_7.5rem_10.75rem]';
const DESKTOP_GRID_READONLY = 'grid-cols-[minmax(12rem,1fr)_minmax(7rem,9.5rem)_6.25rem_7.5rem_5.75rem]';

const size = (bytes: number) => formatBytes(bytes, 1000);

const features = tableFeatures({
  columnFilteringFeature,
  globalFilteringFeature,
  rowSortingFeature,
  filteredRowModel: createFilteredRowModel(),
  sortedRowModel: createSortedRowModel(),
  filterFns: { includesString: filterFn_includesString },
  sortFns: { alphanumeric: sortFn_alphanumeric, basic: sortFn_basic, text: sortFn_text },
});

const columnHelper = createColumnHelper<typeof features, AdminBook>();

interface Props {
  books: AdminBook[];
  isDesktop: boolean;
  movable: boolean;
  moveStarting: boolean;
  movingIds: Set<string>;
  selectedIds: string[];
  busy: boolean;
  search: string;
  storageFilter: string;
  sorting: SortingState;
  onSortingChange: OnChangeFn<SortingState>;
  onToggleOne: (bookId: string, checked: boolean) => void;
  onToggleAllVisible: (bookIds: string[], checked: boolean) => void;
  onMoveOne: (book: AdminBook) => void;
  onDeleteOne: (book: AdminBook) => void;
}

function SortIcon({ direction }: { direction: false | 'asc' | 'desc' }) {
  if (direction === 'asc') return <ArrowUp size={14} aria-hidden="true" className="shrink-0 text-primary" />;
  if (direction === 'desc') return <ArrowDown size={14} aria-hidden="true" className="shrink-0 text-primary" />;
  return <ArrowUpDown size={14} aria-hidden="true" className="shrink-0 text-on-surface-variant/60" />;
}

/**
 * Virtualized, sortable, filterable Hosting Admin Books table (spec 040 FR-8).
 * Desktop (>= 1024 px): dense role="table" with fixed virtual rows.
 * Mobile (< 1024 px): compact virtualized card list.
 */
export function AdminBooksTable({
  books,
  isDesktop,
  movable,
  moveStarting,
  movingIds,
  selectedIds,
  busy,
  search,
  storageFilter,
  sorting,
  onSortingChange,
  onToggleOne,
  onToggleAllVisible,
  onMoveOne,
  onDeleteOne,
}: Props) {
  const { t, i18n } = useLingui();
  const scrollerRef = useRef<HTMLDivElement>(null);
  const selectedSet = useMemo(() => new Set(selectedIds), [selectedIds]);
  const columnFilters = useMemo<ColumnFiltersState>(
    () => (storageFilter ? [{ id: 'audioStorage', value: storageFilter }] : []),
    [storageFilter],
  );

  const columns = useMemo(
    () =>
      columnHelper.columns([
        columnHelper.accessor('title', {
          header: () => t`Title`,
          sortFn: 'alphanumeric',
        }),
        columnHelper.accessor('audioStorage', {
          header: () => t`Audio Storage`,
          enableSorting: false,
          filterFn: (row, _columnId, filterValue) => matchesStorageFilter(row.original, String(filterValue)),
        }),
        columnHelper.accessor('audioBytes', {
          header: () => t`Audio size`,
          sortFn: 'basic',
        }),
        columnHelper.accessor('publishedAt', {
          header: () => t`Published`,
          sortFn: (a, b) => Date.parse(a.original.publishedAt) - Date.parse(b.original.publishedAt),
        }),
      ]),
    [t],
  );

  const table = useTable(
    {
      features,
      data: books,
      columns,
      state: {
        globalFilter: search,
        columnFilters,
        sorting,
      },
      onSortingChange: (updater) => onSortingChange((prev) => functionalUpdate(updater, prev)),
      globalFilterFn: (row, _columnId, filterValue) => {
        const needle = String(filterValue).trim().toLowerCase();
        if (!needle) return true;
        return row.original.title.toLowerCase().includes(needle);
      },
      enableSortingRemoval: false,
    },
    (state) => ({
      globalFilter: state.globalFilter,
      columnFilters: state.columnFilters,
      sorting: state.sorting,
    }),
  );

  const rows = table.getRowModel().rows;
  const selectableIds = useMemo(
    () => rows.filter((r) => r.original.configured && !movingIds.has(r.original.id)).map((r) => r.original.id),
    [rows, movingIds],
  );
  const allVisibleSelected = selectableIds.length > 0 && selectableIds.every((id) => selectedSet.has(id));

  const virtual = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollerRef.current,
    estimateSize: () => (isDesktop ? ROW_HEIGHT : CARD_HEIGHT),
    getItemKey: (index) => `${isDesktop ? 'd' : 'm'}:${rows[index].original.id}`,
    overscan: 8,
  });

  useEffect(() => {
    virtual.measure();
  }, [isDesktop, virtual]);

  useEffect(() => {
    virtual.scrollToOffset(0);
    // Reset scroll position when search, filter, or sort changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [search, storageFilter, sorting]);

  const formatDate = (iso: string) => {
    const ms = Date.parse(iso);
    if (Number.isNaN(ms)) return iso;
    return new Date(ms).toLocaleDateString(i18n.locale, { dateStyle: 'medium' });
  };

  if (rows.length === 0) {
    return (
      <p className="rounded-xl bg-surface-low p-5 text-sm text-on-surface-variant">
        <Trans>No published books match the current filters.</Trans>
      </p>
    );
  }

  const sortHeader = (columnId: string, label: ReactNode, alignRight = false) => {
    const column = table.getColumn(columnId);
    const dir = column?.getIsSorted() ?? false;
    const ariaSort = dir === 'asc' ? 'ascending' : dir === 'desc' ? 'descending' : 'none';
    return (
      <div role="columnheader" aria-sort={ariaSort} className={`flex items-center ${alignRight ? 'justify-end' : ''}`}>
        <button
          type="button"
          onClick={() => column?.toggleSorting(dir === 'asc')}
          className="inline-flex min-h-9 items-center gap-1.5 rounded-lg px-1.5 text-xs font-semibold uppercase tracking-wide text-on-surface-variant hover:bg-surface-high hover:text-on-surface"
        >
          <span>{label}</span>
          <SortIcon direction={dir} />
        </button>
      </div>
    );
  };

  if (isDesktop) {
    const gridCols = movable ? DESKTOP_GRID_MOVABLE : DESKTOP_GRID_READONLY;
    const minTableWidth = movable ? 'min-w-[52rem]' : 'min-w-[44rem]';
    return (
      <div className="overflow-x-auto rounded-2xl border border-surface-high bg-surface-low">
        <div role="table" aria-label={t`Published books`} className={`flex flex-col ${minTableWidth}`}>
          <div role="rowgroup" className="border-b border-surface-high bg-surface-container px-3 py-2">
            <div role="row" className={`grid items-center gap-3 ${gridCols}`}>
              {movable ? (
                <div role="columnheader" className="flex items-center justify-center">
                  <input
                    type="checkbox"
                    aria-label={t`Select all visible books`}
                    className="size-4 accent-accent"
                    disabled={selectableIds.length === 0}
                    checked={allVisibleSelected}
                    onChange={(e) => onToggleAllVisible(selectableIds, e.target.checked)}
                  />
                </div>
              ) : null}
              {sortHeader('title', <Trans>Title</Trans>)}
              <div role="columnheader" className="px-1.5 text-xs font-semibold uppercase tracking-wide text-on-surface-variant">
                <Trans>Audio Storage</Trans>
              </div>
              {sortHeader('audioBytes', <Trans>Audio size</Trans>, true)}
              {sortHeader('publishedAt', <Trans>Published</Trans>)}
              <div role="columnheader" className="px-1.5 text-right text-xs font-semibold uppercase tracking-wide text-on-surface-variant">
                <Trans>Actions</Trans>
              </div>
            </div>
          </div>

          <div
            ref={scrollerRef}
            role="rowgroup"
            className="max-h-[calc(100dvh-18rem)] min-h-48 overflow-y-auto"
            data-testid="admin-books-scroller"
          >
            <div className="relative w-full" style={{ height: virtual.getTotalSize() }}>
              {virtual.getVirtualItems().map((v) => {
                const book = rows[v.index].original;
                const isMoving = movingIds.has(book.id);
                const checked = selectedSet.has(book.id);
                const audio = size(book.audioBytes);
                const { title, audioStorage } = book;
                return (
                  <div
                    key={v.key}
                    role="row"
                    data-index={v.index}
                    className={`absolute inset-x-0 top-0 grid h-14 items-center gap-3 border-b border-surface-high/60 px-3 text-sm transition-colors hover:bg-surface-high/50 ${gridCols} ${
                      checked ? 'bg-accent/10' : ''
                    }`}
                    style={{ transform: `translateY(${v.start}px)` }}
                  >
                    {movable ? (
                      <div role="cell" className="flex items-center justify-center">
                        <input
                          type="checkbox"
                          aria-label={title}
                          className="size-4 accent-accent"
                          disabled={!book.configured || isMoving}
                          checked={checked}
                          onChange={(e) => onToggleOne(book.id, e.target.checked)}
                        />
                      </div>
                    ) : null}

                    <div role="cell" className="min-w-0">
                      <p className="truncate font-medium text-on-surface" title={title}>
                        {title}
                      </p>
                      {isMoving ? (
                        <p className="truncate text-xs text-primary">
                          <Trans>Its audio is being moved.</Trans>
                        </p>
                      ) : !book.configured ? (
                        <p className="truncate text-xs text-error">
                          <Trans>This storage is not configured. The audio cannot be played.</Trans>
                        </p>
                      ) : null}
                    </div>

                    <div role="cell" className="min-w-0">
                      <span
                        className={`inline-flex max-w-full items-center truncate rounded-full px-2.5 py-0.5 text-xs font-medium ${
                          book.configured ? 'bg-surface-high text-on-surface-variant' : 'bg-surface-highest text-error'
                        }`}
                      >
                        {audioStorage}
                      </span>
                    </div>

                    <div role="cell" className="text-right tabular-nums text-on-surface-variant">
                      {audio}
                    </div>

                    <div role="cell" className="tabular-nums text-on-surface-variant">
                      {formatDate(book.publishedAt)}
                    </div>

                    <div role="cell" className="flex items-center justify-end gap-1.5">
                      {movable ? (
                        <button
                          type="button"
                          disabled={!book.configured || isMoving || moveStarting}
                          onClick={() => onMoveOne(book)}
                          aria-label={t`Move ${title}`}
                          className="inline-flex min-h-9 shrink-0 items-center gap-1.5 rounded-full bg-surface-high px-3 text-xs font-medium text-on-surface hover:bg-surface-highest disabled:opacity-50"
                        >
                          <ArrowRightLeft size={14} aria-hidden="true" />
                          <Trans>Move</Trans>
                        </button>
                      ) : null}
                      <button
                        type="button"
                        disabled={busy || isMoving}
                        onClick={() => onDeleteOne(book)}
                        aria-label={t`Delete ${title}`}
                        className="inline-flex min-h-9 shrink-0 items-center gap-1.5 rounded-full bg-surface-high px-3 text-xs font-medium text-error hover:bg-surface-highest disabled:opacity-50"
                      >
                        <Trash2 size={14} aria-hidden="true" />
                        <Trans>Delete</Trans>
                      </button>
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div
      ref={scrollerRef}
      className="max-h-[calc(100dvh-18rem)] min-h-48 overflow-y-auto"
      data-testid="admin-books-scroller"
    >
      <div role="list" aria-label={t`Published books`} className="relative w-full" style={{ height: virtual.getTotalSize() }}>
        {virtual.getVirtualItems().map((v) => {
          const book = rows[v.index].original;
          const isMoving = movingIds.has(book.id);
          const checked = selectedSet.has(book.id);
          const audio = size(book.audioBytes);
          const { title, audioStorage } = book;
          return (
            <div
              key={v.key}
              role="listitem"
              data-index={v.index}
              ref={virtual.measureElement}
              className="absolute inset-x-0 top-0 pb-3"
              style={{ transform: `translateY(${v.start}px)` }}
            >
              <div className={`grid gap-2.5 rounded-2xl border bg-surface-low p-4 text-sm ${checked ? 'border-accent/60 bg-accent/5' : 'border-surface-high/60'}`}>
                <div className="flex items-start gap-3">
                  {movable ? (
                    <input
                      type="checkbox"
                      aria-label={title}
                      className="mt-1 size-5 shrink-0 accent-accent"
                      disabled={!book.configured || isMoving}
                      checked={checked}
                      onChange={(e) => onToggleOne(book.id, e.target.checked)}
                    />
                  ) : null}
                  <div className="min-w-0 flex-1">
                    <p className="break-words font-medium text-on-surface">{title}</p>
                    <div className="mt-1.5 flex flex-wrap items-center gap-2 text-xs text-on-surface-variant">
                      <span
                        className={`inline-flex items-center rounded-full px-2.5 py-0.5 font-medium ${
                          book.configured ? 'bg-surface-high text-on-surface-variant' : 'bg-surface-highest text-error'
                        }`}
                      >
                        {audioStorage}
                      </span>
                      <span className="tabular-nums">{audio}</span>
                      <span className="tabular-nums">{formatDate(book.publishedAt)}</span>
                    </div>
                  </div>
                </div>

                {isMoving ? (
                  <p className="text-xs text-primary">
                    <Trans>Its audio is being moved.</Trans>
                  </p>
                ) : !book.configured ? (
                  <p className="text-xs text-error">
                    <Trans>This storage is not configured. The audio cannot be played.</Trans>
                  </p>
                ) : null}

                <div className="flex flex-wrap gap-2">
                  {movable ? (
                    <button
                      type="button"
                      disabled={!book.configured || isMoving || moveStarting}
                      onClick={() => onMoveOne(book)}
                      aria-label={t`Move ${title}`}
                      className="inline-flex min-h-11 items-center gap-2 rounded-full bg-surface-high px-4 text-sm font-medium text-on-surface disabled:opacity-50"
                    >
                      <ArrowRightLeft size={16} aria-hidden="true" />
                      <Trans>Move</Trans>
                    </button>
                  ) : null}
                  <button
                    type="button"
                    disabled={busy || isMoving}
                    onClick={() => onDeleteOne(book)}
                    aria-label={t`Delete ${title}`}
                    className="inline-flex min-h-11 items-center gap-2 rounded-full bg-surface-high px-4 text-sm font-medium text-error disabled:opacity-50"
                  >
                    <Trash2 size={16} aria-hidden="true" />
                    <Trans>Delete</Trans>
                  </button>
                </div>
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}

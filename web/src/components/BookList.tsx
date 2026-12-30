import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Link } from 'react-router-dom';
import {
  columnFilteringFeature,
  createColumnHelper,
  createFilteredRowModel,
  createSortedRowModel,
  filterFn_includesString,
  globalFilteringFeature,
  rowSortingFeature,
  sortFn_alphanumeric,
  sortFn_basic,
  sortFn_text,
  tableFeatures,
  useTable,
  type SortingState,
} from '@tanstack/react-table';
import { useVirtualizer } from '@tanstack/react-virtual';
import { ArrowDown, ArrowUp, ArrowUpDown } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import { booksApi, type BookSummary } from '../api/books';
import type { BookRowStatus } from '../hooks/useBookStatuses';
import { useNumber } from '../hooks/useNumber';
import { Menu } from './Menu';

const ROW_HEIGHT = 68;
const DESKTOP_GRID = 'grid-cols-[minmax(16rem,1fr)_6.5rem_6.5rem_9.5rem_9rem_3rem]';
const DEFAULT_SORT: SortingState = [{ id: 'title', desc: false }];

interface BookRow {
  book: BookSummary;
  status: BookRowStatus | undefined;
}

const features = tableFeatures({
  columnFilteringFeature,
  globalFilteringFeature,
  rowSortingFeature,
  filteredRowModel: createFilteredRowModel(),
  sortedRowModel: createSortedRowModel(),
  filterFns: { includesString: filterFn_includesString },
  sortFns: { alphanumeric: sortFn_alphanumeric, basic: sortFn_basic, text: sortFn_text },
});

const columnHelper = createColumnHelper<typeof features, BookRow>();

function narratedScore(status: BookRowStatus | undefined): number {
  if (!status?.narrated) return -1;
  return status.narrated.total > 0 ? status.narrated.done / status.narrated.total : 0;
}

function compareNarrated(a: BookRowStatus | undefined, b: BookRowStatus | undefined): number {
  const diff = narratedScore(a) - narratedScore(b);
  if (diff !== 0) return diff;
  const doneDiff = (a?.narrated?.done ?? -1) - (b?.narrated?.done ?? -1);
  if (doneDiff !== 0) return doneDiff;
  return (a?.narrated?.total ?? -1) - (b?.narrated?.total ?? -1);
}

function publishedRank(state: BookRowStatus['published'] | undefined): number {
  if (state === 'published') return 3;
  if (state === 'changed') return 2;
  if (state === 'none') return 1;
  return 0;
}

interface Props {
  books: BookSummary[];
  /** Narration and publish state per Book; a Book that is absent is still loading. */
  statuses: Map<string, BookRowStatus>;
  /** Client-side search query matching Book title or author. */
  search?: string;
  onDelete: (book: BookSummary) => void;
}

function Published({ state }: { state: BookRowStatus['published'] | undefined }) {
  if (state === 'published') return <Trans>Published</Trans>;
  if (state === 'changed') return <span className="text-primary"><Trans>Changed since</Trans></span>;
  if (state === 'none') return <Trans>Not published</Trans>;
  return <>—</>;
}

function SortIcon({ direction }: { direction: false | 'asc' | 'desc' }) {
  if (direction === 'asc') return <ArrowUp size={14} aria-hidden="true" className="shrink-0 text-primary" />;
  if (direction === 'desc') return <ArrowDown size={14} aria-hidden="true" className="shrink-0 text-primary" />;
  return <ArrowUpDown size={14} aria-hidden="true" className="shrink-0 text-on-surface-variant/60" />;
}

/**
 * Virtualized, sortable Studio Books table (spec 040 FR-12).
 * Desktop-only compact density (>= 1024 px). Presentational.
 */
export function BookList({ books, statuses, search = '', onDelete }: Props) {
  const { t, i18n } = useLingui();
  const number = useNumber();
  const scrollerRef = useRef<HTMLDivElement>(null);
  const [sorting, setSorting] = useState<SortingState>(DEFAULT_SORT);

  const data = useMemo<BookRow[]>(
    () => books.map((book) => ({ book, status: statuses.get(book.id) })),
    [books, statuses],
  );

  const columns = useMemo(
    () =>
      columnHelper.columns([
        columnHelper.accessor((row) => row.book.title, {
          id: 'title',
          header: () => t`Book`,
          sortFn: (a, b) =>
            a.original.book.title.localeCompare(b.original.book.title, i18n.locale, {
              numeric: true,
              sensitivity: 'base',
            }),
        }),
        columnHelper.accessor((row) => row.book.language, {
          id: 'language',
          header: () => t`Language`,
          sortFn: 'text',
        }),
        columnHelper.accessor((row) => row.book.chapterCount, {
          id: 'chapters',
          header: () => t`Chapters`,
          sortFn: 'basic',
        }),
        columnHelper.accessor((row) => narratedScore(row.status), {
          id: 'narrated',
          header: () => t`Narrated`,
          sortFn: (a, b) => compareNarrated(a.original.status, b.original.status),
        }),
        columnHelper.accessor((row) => publishedRank(row.status?.published), {
          id: 'published',
          header: () => t`Published`,
          sortFn: 'basic',
        }),
      ]),
    [t, i18n.locale],
  );

  const table = useTable(
    {
      features,
      data,
      columns,
      state: {
        globalFilter: search,
        sorting,
      },
      onSortingChange: setSorting,
      globalFilterFn: (row, _columnId, filterValue) => {
        const needle = String(filterValue).trim().toLowerCase();
        if (!needle) return true;
        const { title, author } = row.original.book;
        return title.toLowerCase().includes(needle) || author.toLowerCase().includes(needle);
      },
      enableSortingRemoval: false,
    },
    (state) => ({
      globalFilter: state.globalFilter,
      sorting: state.sorting,
    }),
  );

  const rows = table.getRowModel().rows;

  const virtual = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollerRef.current,
    estimateSize: () => ROW_HEIGHT,
    getItemKey: (index) => rows[index].original.book.id,
    overscan: 8,
  });

  useEffect(() => {
    virtual.scrollToOffset(0);
    if (scrollerRef.current) scrollerRef.current.scrollTop = 0;
    // Reset scroll position when search or sort changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [search, sorting]);

  const sortHeader = (columnId: string, label: ReactNode, alignRight = false) => {
    const column = table.getColumn(columnId);
    const dir = column?.getIsSorted() ?? false;
    const ariaSort = dir === 'asc' ? 'ascending' : dir === 'desc' ? 'descending' : 'none';
    return (
      <div role="columnheader" aria-sort={ariaSort} className={`flex items-center ${alignRight ? 'justify-end' : ''}`}>
        <button
          type="button"
          onClick={() => column?.toggleSorting(dir === 'asc')}
          className="inline-flex min-h-8 items-center gap-1.5 rounded-md px-1 text-xs font-medium uppercase tracking-wide text-outline hover:bg-surface-high hover:text-on-surface"
        >
          <span>{label}</span>
          <SortIcon direction={dir} />
        </button>
      </div>
    );
  };

  if (rows.length === 0) {
    return (
      <p className="rounded-xl bg-surface-low px-6 py-10 text-center text-sm text-on-surface-variant">
        <Trans>No books match your search.</Trans>
      </p>
    );
  }

  return (
    <div className="overflow-hidden rounded-xl bg-surface-low">
      <div role="table" aria-label={t`Books`} className="flex flex-col text-left text-sm">
        <div role="rowgroup" className="border-b border-surface-high bg-surface-container px-4 py-2">
          <div role="row" className={`grid items-center gap-3 ${DESKTOP_GRID}`}>
            {sortHeader('title', <Trans>Book</Trans>)}
            {sortHeader('language', <Trans>Language</Trans>)}
            {sortHeader('chapters', <Trans>Chapters</Trans>)}
            {sortHeader('narrated', <Trans>Narrated</Trans>)}
            {sortHeader('published', <Trans>Published</Trans>)}
            <div role="columnheader" className="text-right">
              <span className="sr-only">
                <Trans>Actions</Trans>
              </span>
            </div>
          </div>
        </div>

        <div
          ref={scrollerRef}
          role="rowgroup"
          className="max-h-[calc(100dvh-14rem)] min-h-48 overflow-y-auto"
          data-testid="studio-books-scroller"
        >
          <div className="relative w-full" style={{ height: virtual.getTotalSize() }}>
            {virtual.getVirtualItems().map((v) => {
              const { book: b, status: row } = rows[v.index].original;
              const done = number(row?.narrated?.done ?? 0);
              const total = number(row?.narrated?.total ?? 0);
              return (
                <div
                  key={v.key}
                  role="row"
                  data-index={v.index}
                  className={`absolute inset-x-0 top-0 grid h-[68px] items-center gap-3 border-b border-surface-high px-4 hover:bg-surface-container ${DESKTOP_GRID}`}
                  style={{ transform: `translateY(${v.start}px)` }}
                >
                  <div role="cell" className="flex min-w-0 items-center gap-3">
                    {b.hasCover ? (
                      <img src={booksApi.coverUrl(b.id, b.updatedAt)} alt="" className="h-14 w-10 shrink-0 rounded-md object-cover" />
                    ) : (
                      <div aria-hidden="true" className="h-14 w-10 shrink-0 rounded-md bg-surface-high" />
                    )}
                    <div className="min-w-0">
                      <Link to={`/books/${b.id}`} title={b.title} className="block truncate font-semibold text-primary">
                        {b.title}
                      </Link>
                      <p className="truncate text-on-surface-variant">{b.author}</p>
                    </div>
                  </div>
                  <div role="cell">
                    <span className="rounded-md bg-surface-high px-2 py-0.5 text-xs">{b.language.toUpperCase()}</span>
                  </div>
                  <div role="cell" className="tabular-nums text-on-surface-variant">
                    {number(b.chapterCount)}
                  </div>
                  <div role="cell" className="tabular-nums text-on-surface-variant">
                    {row?.narrated ? <Trans>{done} of {total}</Trans> : '—'}
                  </div>
                  <div role="cell" className="text-on-surface-variant">
                    <Published state={row?.published} />
                  </div>
                  <div role="cell" className="flex justify-end">
                    <Menu
                      label={t`Actions for ${b.title}`}
                      title={t`More actions`}
                      actions={() => [{ id: 'delete', label: t`Delete`, danger: true, onSelect: () => onDelete(b) }]}
                    />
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

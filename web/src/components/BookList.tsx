import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Link } from 'react-router-dom';
import {
  columnFilteringFeature,
  createColumnHelper,
  createFilteredRowModel,
  createSortedRowModel,
  globalFilteringFeature,
  rowSortingFeature,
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
import { fold } from '../lib/chapterFilter';
import { formatSeriesLabel, groupBooksBySeries, normalizeSeriesName, sortSeriesBooks } from '../lib/series';
import { Menu } from './Menu';

const ROW_HEIGHT = 68;
const GROUP_HEADER_HEIGHT = 36;
const DESKTOP_GRID = 'grid-cols-[minmax(16rem,1fr)_7.25rem_8rem_9.5rem_9.5rem_3rem]';
const DEFAULT_SORT: SortingState = [{ id: 'title', desc: false }];

interface BookRow {
  book: BookSummary;
  status: BookRowStatus | undefined;
}

// `columnFilteringFeature` is required by `@tanstack/table-core` v9 when `globalFilteringFeature` is enabled.
const features = tableFeatures({
  columnFilteringFeature,
  globalFilteringFeature,
  rowSortingFeature,
  filteredRowModel: createFilteredRowModel(),
  sortedRowModel: createSortedRowModel(),
  sortFns: { basic: sortFn_basic, text: sortFn_text },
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
  /** Client-side search query matching Book title, author, or Series. */
  search?: string;
  /** Optional Series name filter. */
  seriesFilter?: string;
  /** When true, groups Books under Series headings ordered by Series order. */
  groupBySeries?: boolean;
  onSelectSeries?: (series: string) => void;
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
export function BookList({
  books,
  statuses,
  search = '',
  seriesFilter = '',
  groupBySeries = false,
  onSelectSeries,
  onDelete,
}: Props) {
  const { t, i18n } = useLingui();
  const number = useNumber();
  const scrollerRef = useRef<HTMLDivElement>(null);
  const [sorting, setSorting] = useState<SortingState>(DEFAULT_SORT);

  const data = useMemo<BookRow[]>(() => {
    const activeSeries = normalizeSeriesName(seriesFilter);
    const filtered = activeSeries
      ? books.filter((b) => normalizeSeriesName(b.series) === activeSeries)
      : books;
    return filtered.map((book) => ({ book, status: statuses.get(book.id) }));
  }, [books, statuses, seriesFilter]);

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
        const needle = fold(String(filterValue).trim());
        if (!needle) return true;
        const { title, author, series } = row.original.book;
        return fold(title).includes(needle) || fold(author).includes(needle) || fold(series ?? '').includes(needle);
      },
      enableSortingRemoval: false,
    },
    (state) => ({
      globalFilter: state.globalFilter,
      sorting: state.sorting,
    }),
  );

  const rows = table.getRowModel().rows;

  type VirtualEntry =
    | { kind: 'header'; key: string; series: string; count: number }
    | { kind: 'book'; key: string; row: BookRow };

  const isDefaultSort = sorting.length === 1 && sorting[0].id === 'title' && !sorting[0].desc;

  const entries = useMemo<VirtualEntry[]>(() => {
    if (!groupBySeries) {
      if (normalizeSeriesName(seriesFilter) && isDefaultSort) {
        const ordered = sortSeriesBooks(
          rows.map((r) => ({ ...r.original.book, _row: r.original })),
          i18n.locale,
        );
        return ordered.map((b) => ({ kind: 'book', key: b.id, row: b._row }));
      }
      return rows.map((r) => ({ kind: 'book', key: r.original.book.id, row: r.original }));
    }
    const groups = groupBooksBySeries(
      rows.map((r) => ({ ...r.original.book, _row: r.original })),
      i18n.locale,
    );
    const out: VirtualEntry[] = [];
    for (const g of groups) {
      out.push({ kind: 'header', key: `series:${g.series || '__none__'}`, series: g.series, count: g.books.length });
      for (const b of g.books) {
        out.push({ kind: 'book', key: b.id, row: b._row });
      }
    }
    return out;
  }, [groupBySeries, rows, seriesFilter, isDefaultSort, i18n.locale]);

  const virtual = useVirtualizer({
    count: entries.length,
    getScrollElement: () => scrollerRef.current,
    estimateSize: (index) => (entries[index]?.kind === 'header' ? GROUP_HEADER_HEIGHT : ROW_HEIGHT),
    getItemKey: (index) => entries[index].key,
    overscan: 8,
  });

  useEffect(() => {
    virtual.scrollToOffset(0);
    if (scrollerRef.current) scrollerRef.current.scrollTop = 0;
    // Reset scroll position when search, sort, or grouping changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [search, sorting, seriesFilter, groupBySeries]);

  const sortHeader = (columnId: string, label: ReactNode) => {
    const column = table.getColumn(columnId);
    const dir = groupBySeries ? false : (column?.getIsSorted() ?? false);
    const ariaSort = dir === 'asc' ? 'ascending' : dir === 'desc' ? 'descending' : 'none';
    return (
      <div role="columnheader" aria-sort={ariaSort} className="flex items-center">
        <button
          type="button"
          disabled={groupBySeries}
          onClick={() => column?.toggleSorting(dir === 'asc')}
          className="inline-flex min-h-8 items-center gap-1.5 whitespace-nowrap rounded-md px-1 text-xs font-medium uppercase tracking-wide text-outline hover:bg-surface-high hover:text-on-surface disabled:cursor-default disabled:hover:bg-transparent disabled:hover:text-outline"
        >
          <span>{label}</span>
          {groupBySeries ? null : <SortIcon direction={dir} />}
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
    <div className="flex min-h-0 flex-col overflow-hidden rounded-xl bg-surface-low">
      <div role="table" aria-label={t`Books`} className="flex min-h-0 flex-col text-left text-sm">
        <div role="rowgroup" className="shrink-0 border-b border-surface-high bg-surface-container px-4 py-2">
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
          className="min-h-0 flex-1 overflow-y-auto"
          data-testid="studio-books-scroller"
        >
          <div className="relative w-full" style={{ height: virtual.getTotalSize() }}>
            {virtual.getVirtualItems().map((v) => {
              const entry = entries[v.index];
              if (entry.kind === 'header') {
                return (
                  <div
                    key={v.key}
                    role="row"
                    data-index={v.index}
                    className="absolute inset-x-0 top-0 flex h-[36px] items-center gap-2 border-b border-surface-high bg-surface-container/70 px-4 text-xs font-semibold uppercase tracking-wide text-on-surface-variant"
                    style={{ transform: `translateY(${v.start}px)` }}
                  >
                    <div role="cell" className="flex items-center gap-2">
                      <span>{entry.series ? entry.series : <Trans>Standalone</Trans>}</span>
                      <span className="tabular-nums opacity-70">({number(entry.count)})</span>
                    </div>
                  </div>
                );
              }
              const { book: b, status: row } = entry.row;
              const done = number(row?.narrated?.done ?? 0);
              const total = number(row?.narrated?.total ?? 0);
              const seriesLabel = formatSeriesLabel(b.series, b.seriesIndex);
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
                      <div className="flex min-w-0 items-center gap-2">
                        <p className="truncate text-on-surface-variant">{b.author}</p>
                        {seriesLabel ? (
                          onSelectSeries && b.series ? (
                            <button
                              type="button"
                              title={seriesLabel}
                              onClick={() => onSelectSeries(b.series!)}
                              className="max-w-48 truncate rounded-md bg-surface-high px-1.5 py-0.5 text-[11px] font-medium text-primary hover:bg-surface-highest"
                            >
                              {seriesLabel}
                            </button>
                          ) : (
                            <span
                              title={seriesLabel}
                              className="max-w-48 truncate rounded-md bg-surface-high px-1.5 py-0.5 text-[11px] font-medium text-on-surface-variant"
                            >
                              {seriesLabel}
                            </span>
                          )
                        ) : null}
                      </div>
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

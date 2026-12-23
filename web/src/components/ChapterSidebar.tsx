import { useEffect, useRef, type ReactNode } from 'react';
import { Plural, Trans, useLingui } from '@lingui/react/macro';
import { useNumber } from '../hooks/useNumber';
import type { StateFilter } from '../lib/chapterFilter';
import { NarrateOutdated } from './NarrateOutdated';
import { ChapterFilterMenu, useFilterNames } from './ChapterFilterMenu';
import { SelectAll } from './SelectAll';

interface Props {
  query: string;
  onQuery: (value: string) => void;
  filter: StateFilter;
  onFilter: (next: StateFilter) => void;
  /** Rows shown and Chapters in the Book. */
  shown: number;
  total: number;
  /** The included outdated Chapters: while the Outdated filter is on, one button narrates them all. */
  outdated: { count: number; blocked: string; onNarrate: () => void };
  /** Takes the place of the search row while Chapters are selected. */
  selection: ReactNode;
  /** The checkbox at the head of the list: how many shown rows are selected, and what a click on it does. */
  selectAll: { chosen: number; onToggle: () => void };
  /** Chapters that may be joined to others; nothing shows while the count is 0. */
  joined: { count: number; front: number; onReview: () => void; onDismiss: () => void };
  children: ReactNode;
}

/** The left column of the Book page: search and filter (or the selection), the Chapter list and its footer. */
export function ChapterSidebar({ query, onQuery, filter, onFilter, shown, total, outdated, selection, selectAll, joined, children }: Props) {
  const { t } = useLingui();
  const number = useNumber();
  const names = useFilterNames();
  const search = useRef<HTMLInputElement>(null);
  const root = useRef<HTMLElement>(null);
  const selecting = selection !== null;
  // The selection bar goes away with its buttons: focus that was on one of them moves to the search field.
  const inBar = useRef(false);
  useEffect(() => {
    if (selecting) return;
    const active = document.activeElement;
    if (inBar.current && (!active || active === document.body)) search.current?.focus();
    inBar.current = false;
  }, [selecting]);
  const filtered = filter !== 'all' || query.trim() !== '';
  const some = number(shown);
  const all = number(total);
  return (
    <section ref={root} aria-label={t`Chapters`} className="flex w-[280px] shrink-0 flex-col border-r border-surface-high xl:w-80">
      <h2 className="sr-only">
        <Trans>Chapters</Trans>
      </h2>
      <div className="shrink-0 border-b border-surface-high p-2">
        {/* The checkbox stays outside what swaps, so it keeps its place and the keyboard focus. */}
        <div className="flex items-start gap-1">
          {/* As wide as a row's checkbox column, so the two line up. */}
          <span className="flex h-9 w-5 shrink-0 items-center justify-center">
            <SelectAll shown={shown} {...selectAll} />
          </span>
          <div className="min-w-0 flex-1">
            {selecting ? (
              <div
                onFocus={() => {
                  inBar.current = true;
                }}
                onBlur={(e) => {
                  if (e.relatedTarget && !e.currentTarget.contains(e.relatedTarget)) inBar.current = false;
                }}
              >
                {selection}
              </div>
            ) : (
              <div className="flex gap-2">
                <input
                  ref={search}
                  type="search"
                  aria-label={t`Search chapters`}
                  // Beside the head checkbox and a filter's name only the short word fits.
                  placeholder={filter === 'all' ? t`Search chapters…` : t`Search…`}
                  value={query}
                  onChange={(e) => onQuery(e.target.value)}
                  className="min-h-9 min-w-0 flex-1 rounded-lg bg-surface-high px-3 text-sm"
                />
                <ChapterFilterMenu filter={filter} onFilter={onFilter} />
              </div>
            )}
          </div>
        </div>
        {/* Not while a search narrows the list: the button would also act on Chapters it hides. */}
        {!selecting && filter === 'outdated' && query.trim() === '' && outdated.count > 0 ? <NarrateOutdated {...outdated} fallback={search} /> : null}
      </div>
      {joined.count > 0 || joined.front > 0 ? (
        <div className="flex shrink-0 flex-wrap items-center gap-x-3 border-b border-surface-high bg-surface-low px-3 py-1.5 text-sm">
          <p role="status">
            {joined.count > 0 ? <Plural value={joined.count} one="# chapter may be joined to others." other="# chapters may be joined to others." /> : null}
            {joined.count > 0 && joined.front > 0 ? ' ' : null}
            {joined.front > 0 ? <Plural value={joined.front} one="Front page found." other="# front pages found." /> : null}
          </p>
          <span className="flex gap-3">
            <button type="button" onClick={joined.onReview} className="min-h-7 rounded font-medium text-primary hover:underline focus-visible:outline focus-visible:outline-primary">
              <Trans>Review</Trans>
            </button>
            <button
              type="button"
              onClick={() => {
                // The notice goes away with this button.
                if (search.current) search.current.focus();
                else root.current?.querySelector<HTMLElement>('[data-testid="chapter-scroller"]')?.focus();
                joined.onDismiss();
              }}
              className="min-h-7 rounded text-on-surface-variant hover:underline focus-visible:outline focus-visible:outline-primary"
            >
              <Trans>Dismiss</Trans>
            </button>
          </span>
        </div>
      ) : null}
      {shown === 0 ? (
        <p className="px-3 py-2 text-sm text-on-surface-variant">
          <Trans>No chapters match.</Trans>
        </p>
      ) : null}
      {children}
      <div className="flex h-8 shrink-0 items-center gap-2 border-t border-surface-high px-3 text-xs text-outline">
        <p role="status" className="min-w-0 flex-1 truncate">
          {filtered ? <Trans>{some} of {all} chapters</Trans> : <Plural value={total} one="# chapter" other="# chapters" />}
          {filter === 'all' ? null : <> · {names[filter]}</>}
        </p>
        {filtered ? (
          <button
            type="button"
            onClick={() => {
              onQuery('');
              onFilter('all');
              // This button goes away with the filter.
              if (search.current) search.current.focus();
              else root.current?.querySelector<HTMLElement>('[data-testid="chapter-scroller"]')?.focus();
            }}
            className="shrink-0 rounded px-1.5 py-0.5 text-primary hover:bg-surface-high"
          >
            {filter === 'all' ? <Trans>Clear search</Trans> : <Trans>Clear filter</Trans>}
          </button>
        ) : null}
      </div>
    </section>
  );
}

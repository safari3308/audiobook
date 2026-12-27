import type { ChapterNarration } from '../api/narration';
import { choiceOf } from './chapterChoice';

/** Lower-cases and strips diacritics so "Dế Mèn" matches "de men". Vietnamese "đ" has no decomposition, so it is mapped by hand. */
export function fold(text: string): string {
  return text
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/đ/gi, 'd')
    .toLowerCase();
}

/** Indexes of the items whose title contains the query, ignoring case and diacritics. An empty query keeps everything. */
export function filterTitles<T extends { title: string }>(items: T[], query: string): T[] {
  const q = fold(query.trim());
  if (!q) return items;
  return items.filter((item) => fold(item.title).includes(q));
}

export const STATE_FILTERS = ['all', 'not-narrated', 'outdated', 'failed', 'text-only', 'leave-out', 'gaps'] as const;
export type StateFilter = (typeof STATE_FILTERS)[number];

interface FilterChapter {
  id: string;
  title: string;
  excluded: boolean;
  textOnly?: boolean;
}

interface Options {
  query: string;
  filter: StateFilter;
  narration?: Map<string, ChapterNarration>;
  gaps: { before: Map<string, unknown>; after: Map<string, unknown> };
}

/** Whether a Chapter belongs in a state filter. A Chapter that is not narrated is only ever "Text only" or
 * "Leave out" (or next to a number gap). */
export function matchesFilter(c: { id: string; excluded: boolean; textOnly?: boolean }, { filter, narration, gaps }: Omit<Options, 'query'>): boolean {
  const state = narration?.get(c.id)?.state ?? 'none';
  switch (filter) {
    case 'not-narrated':
      return !c.excluded && state === 'none';
    case 'outdated':
      return !c.excluded && state === 'stale';
    case 'failed':
      return !c.excluded && state === 'failed';
    case 'text-only':
      return choiceOf(c) === 'text';
    case 'leave-out':
      return choiceOf(c) === 'leaveOut';
    case 'gaps':
      return gaps.before.has(c.id) || gaps.after.has(c.id);
    default:
      return true;
  }
}

/**
 * Chapters the list shows: those matching the title query and the state filter. `keep` names a Chapter that stays
 * although the state filter no longer matches it (the open one, so it does not vanish under the author).
 */
export function visibleChapters<T extends FilterChapter>(items: T[], options: Options, keep?: string): T[] {
  return filterTitles(items, options.query).filter((c) => c.id === keep || matchesFilter(c, options));
}

import type { I18n } from '@lingui/core';
import { sources, type ConsoleEntry, type Source } from '../api/console';
import { consoleMessage, levelNames, sourceNames } from './consoleMessage';

export interface ConsoleFilters {
  /** Empty for every source. */
  source: Source | '';
  problemsOnly: boolean;
  allBooks: boolean;
}

export const defaultFilters: ConsoleFilters = { source: '', problemsOnly: false, allBooks: false };

const filterKey = 'audiobook.studio.console';
const seenKey = 'audiobook.studio.console.seen';

function read(storage: Storage | null, key: string): Record<string, unknown> {
  try {
    const data: unknown = JSON.parse(storage?.getItem(key) ?? 'null');
    return typeof data === 'object' && data !== null ? (data as Record<string, unknown>) : {};
  } catch {
    return {};
  }
}

function write(storage: Storage | null, key: string, value: unknown) {
  try {
    storage?.setItem(key, JSON.stringify(value));
  } catch {
    // a full or refused storage only forgets the choice
  }
}

export function loadFilters(storage: Storage | null): ConsoleFilters {
  const o = read(storage, filterKey);
  return { source: sources.find((s) => s === o.source) ?? '', problemsOnly: o.problemsOnly === true, allBooks: o.allBooks === true };
}

export const saveFilters = (storage: Storage | null, filters: ConsoleFilters) => write(storage, filterKey, filters);

/** Entries without a Book, such as trouble with the TTS service, belong to every Book. So do those of an
 * import: it starts before there is a Book, and its end must show where its start did. */
export const inScope = (e: ConsoleEntry, bookId: string, allBooks: boolean) => allBooks || !e.bookId || e.source === 'import' || e.bookId === bookId;

export function filterEntries(entries: ConsoleEntry[], bookId: string, f: ConsoleFilters): ConsoleEntry[] {
  return entries.filter((e) => (!f.source || e.source === f.source) && (!f.problemsOnly || e.level !== 'info') && inScope(e, bookId, f.allBooks));
}

/** The newest entry of a run the author has had in front of them, per Book. */
export interface Seen {
  run: string;
  books: Record<string, number>;
}

export function loadSeen(storage: Storage | null): Seen {
  const o = read(storage, seenKey);
  const books = typeof o.books === 'object' && o.books !== null && !Array.isArray(o.books) ? Object.entries(o.books).filter(([, n]) => typeof n === 'number') : [];
  return { run: typeof o.run === 'string' ? o.run : '', books: Object.fromEntries(books) as Record<string, number> };
}

/** Saves what was seen, keeping what other tabs saved about the same run. */
export function saveSeen(storage: Storage | null, seen: Seen) {
  const stored = loadSeen(storage);
  const books = { ...seen.books };
  if (stored.run === seen.run) {
    for (const [id, seq] of Object.entries(stored.books)) books[id] = Math.max(seq, books[id] ?? 0);
  }
  write(storage, seenKey, { run: seen.run, books });
}

export const seenUpTo = (seen: Seen, run: string, bookId: string) => (seen.run === run ? (seen.books[bookId] ?? 0) : 0);

export function markSeen(seen: Seen, run: string, bookId: string, seq: number): Seen {
  if (seenUpTo(seen, run, bookId) >= seq) return seen;
  return { run, books: { ...(seen.run === run ? seen.books : {}), [bookId]: seq } };
}

/** The shown rows as plain text, for a bug report. */
export function consoleText(i18n: I18n, entries: ConsoleEntry[]): string {
  return entries
    .map((e) => {
      const time = i18n.date(e.at, { dateStyle: 'short', timeStyle: 'medium' });
      const head = [time, i18n._(levelNames[e.level] ?? levelNames.info), sourceNames[e.source] ? i18n._(sourceNames[e.source]) : e.source, consoleMessage(i18n, e)].join(' | ');
      const chapter = e.chapterTitle ? ` | ${e.chapterTitle}` : '';
      const details = e.details ? `\n    ${e.details.replaceAll('\n', '\n    ')}` : '';
      return head + chapter + details;
    })
    .join('\n');
}

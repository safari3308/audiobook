export interface SeriesBook {
  id: string;
  title: string;
  series?: string;
  seriesIndex?: number;
}

export const MAX_SERIES_LENGTH = 200;

/** Trims a Series name; empty when absent or whitespace only. */
export function normalizeSeriesName(series?: string): string {
  return (series ?? '').trim();
}

/** Parses a Series order input string. Blank means 0 (unspecified). Rejects negative, NaN, and Infinity. */
export function parseSeriesIndex(raw: string): { value: number; valid: boolean } {
  const trimmed = raw.trim();
  if (trimmed === '') return { value: 0, valid: true };
  if (!/^[+-]?(?:\d+\.?\d*|\.\d+)$/.test(trimmed)) return { value: 0, valid: false };
  const n = Number(trimmed);
  if (!Number.isFinite(n) || n < 0) return { value: 0, valid: false };
  return { value: n, valid: true };
}

/** Formats a compact badge label such as "Dune #1" or "Dune #0.5", or just the Series name when order is 0/unset. */
export function formatSeriesLabel(series?: string, seriesIndex?: number): string {
  const name = normalizeSeriesName(series);
  if (!name) return '';
  if (seriesIndex !== undefined && Number.isFinite(seriesIndex) && seriesIndex > 0) {
    return `${name} #${seriesIndex}`;
  }
  return name;
}

/** Returns a copy of Books sorted by seriesIndex ascending, then title (natural, case-insensitive). */
export function sortSeriesBooks<T extends SeriesBook>(books: readonly T[], locale?: string): T[] {
  return [...books].sort((a, b) => {
    const ai = a.seriesIndex !== undefined && Number.isFinite(a.seriesIndex) ? a.seriesIndex : 0;
    const bi = b.seriesIndex !== undefined && Number.isFinite(b.seriesIndex) ? b.seriesIndex : 0;
    if (ai !== bi) return ai - bi;
    return a.title.localeCompare(b.title, locale, { numeric: true, sensitivity: 'base' });
  });
}

/** Returns all Books belonging to the given Series name (trimmed exact match), sorted by order then title. */
export function booksInSeries<T extends SeriesBook>(books: readonly T[], series?: string, locale?: string): T[] {
  const target = normalizeSeriesName(series);
  if (!target) return [];
  return sortSeriesBooks(
    books.filter((b) => normalizeSeriesName(b.series) === target),
    locale,
  );
}

/** Finds the previous and next Books in the same Series relative to current.id. */
export function seriesNeighbors<T extends SeriesBook>(
  books: readonly T[],
  current: SeriesBook,
  locale?: string,
): { prev: T | null; next: T | null } {
  const name = normalizeSeriesName(current.series);
  if (!name) return { prev: null, next: null };
  const members = booksInSeries(books, name, locale);
  const idx = members.findIndex((b) => b.id === current.id);
  if (idx < 0) return { prev: null, next: null };
  return {
    prev: idx > 0 ? members[idx - 1] : null,
    next: idx + 1 < members.length ? members[idx + 1] : null,
  };
}

/** Distinct non-empty Series names sorted alphabetically. */
export function listSeriesNames(books: readonly SeriesBook[], locale?: string): string[] {
  const names = new Set<string>();
  for (const b of books) {
    const name = normalizeSeriesName(b.series);
    if (name) names.add(name);
  }
  return [...names].sort((a, b) => a.localeCompare(b, locale, { numeric: true, sensitivity: 'base' }));
}

export interface SeriesGroup<T extends SeriesBook> {
  series: string;
  books: T[];
}

/** Groups Books by Series name (sorted alphabetically), each group sorted by seriesIndex then title, ungrouped last. */
export function groupBooksBySeries<T extends SeriesBook>(books: readonly T[], locale?: string): SeriesGroup<T>[] {
  const byName = new Map<string, T[]>();
  const ungrouped: T[] = [];
  for (const b of books) {
    const name = normalizeSeriesName(b.series);
    if (!name) {
      ungrouped.push(b);
      continue;
    }
    const bucket = byName.get(name);
    if (bucket) bucket.push(b);
    else byName.set(name, [b]);
  }
  const names = [...byName.keys()].sort((a, b) => a.localeCompare(b, locale, { numeric: true, sensitivity: 'base' }));
  const groups: SeriesGroup<T>[] = names.map((series) => ({
    series,
    books: sortSeriesBooks(byName.get(series) ?? [], locale),
  }));
  if (ungrouped.length > 0) {
    groups.push({
      series: '',
      books: [...ungrouped].sort((a, b) => a.title.localeCompare(b.title, locale, { numeric: true, sensitivity: 'base' })),
    });
  }
  return groups;
}

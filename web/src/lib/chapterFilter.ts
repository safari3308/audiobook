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

/** Chapters the list shows: those matching the title query and, when `gaps` is given, only the ones next to a jump. */
export function visibleChapters<T extends { id: string; title: string }>(
  items: T[],
  query: string,
  gaps?: { before: Map<string, unknown>; after: Map<string, unknown> },
): T[] {
  const byTitle = new Set(filterTitles(items, query).map((c) => c.id));
  return items.filter((c) => byTitle.has(c.id) && (!gaps || gaps.before.has(c.id) || gaps.after.has(c.id)));
}

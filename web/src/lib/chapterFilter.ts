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

/** Pure helpers for the Chapter list: what is selected, and which Chapter comes next. */

export function toggleOne(selected: ReadonlySet<string>, id: string): Set<string> {
  const next = new Set(selected);
  if (!next.delete(id)) next.add(id);
  return next;
}

/**
 * Selects (or, with `on` false, deselects) every row between `anchor` and `id` in the order shown. Without a usable
 * anchor only `id` changes.
 */
export function selectRange(selected: ReadonlySet<string>, rows: string[], anchor: string | null, id: string, on: boolean): Set<string> {
  const to = rows.indexOf(id);
  const from = anchor === null ? -1 : rows.indexOf(anchor);
  const ids = from < 0 || to < 0 ? [id] : rows.slice(Math.min(from, to), Math.max(from, to) + 1);
  const next = new Set(selected);
  for (const x of ids) {
    if (on) next.add(x);
    else next.delete(x);
  }
  return next;
}

/**
 * The shown row one step from the open Chapter, or null at the ends. When the open Chapter is not shown, the step
 * starts from its place in the Book; with nothing open it starts at the first row.
 */
export function neighbourRow(all: string[], rows: string[], current: string | undefined, delta: 1 | -1): string | null {
  if (rows.length === 0) return null;
  if (!current || !all.includes(current)) return rows[0];
  const at = rows.indexOf(current);
  if (at >= 0) return rows[at + delta] ?? null;
  const shown = new Set(rows);
  for (let i = all.indexOf(current) + delta; i >= 0 && i < all.length; i += delta) if (shown.has(all[i])) return all[i];
  return null;
}

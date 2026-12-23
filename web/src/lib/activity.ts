import type { ConsoleEntry } from '../api/console';

/** The limits of the server's list (internal/activity), so a tab that stays open holds no more than Studio. */
export const PASSAGE_LIMIT = 200;
export const OTHER_LIMIT = 800;
const CHAPTER_KEEP = 200;

/** The list after one more entry: the oldest entry that has to give way is dropped. */
export function appendEntry(entries: ConsoleEntry[], added: ConsoleEntry): ConsoleEntry[] {
  // Only the newest snapshot of the job is of use, as on the server.
  const before = added.job ? entries.map((e) => (e.job ? { ...e, job: undefined } : e)) : entries;
  const all = [...before, added];
  let passages = 0;
  let chapters = 0;
  for (const e of all) {
    if (e.quota === 'passage') passages++;
    else if (e.quota === 'chapter') chapters++;
  }
  let gives: (e: ConsoleEntry) => boolean;
  if (added.quota === 'passage') {
    if (passages <= PASSAGE_LIMIT) return all;
    gives = (e) => e.quota === 'passage';
  } else {
    if (all.length - passages <= OTHER_LIMIT) return all;
    gives = chapters > CHAPTER_KEEP ? (e) => e.quota === 'chapter' : (e) => e.quota !== 'passage';
  }
  const at = all.findIndex(gives);
  if (at >= 0) all.splice(at, 1);
  return all;
}

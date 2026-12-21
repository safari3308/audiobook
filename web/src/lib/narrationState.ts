import type { ChapterNarration } from '../api/narration';

/** Ids of included Chapters whose audio no longer matches the voice, speed or text. */
export function outdatedIds(chapters: { id: string; excluded: boolean }[], states: ChapterNarration[] | undefined): string[] {
  const stale = new Set((states ?? []).filter((s) => s.state === 'stale').map((s) => s.id));
  return chapters.filter((c) => !c.excluded && stale.has(c.id)).map((c) => c.id);
}

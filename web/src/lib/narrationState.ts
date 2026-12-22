import type { ChapterNarration } from '../api/narration';

/** True when the Chapter has audio on disk, up to date or not. */
export const hasAudio = (status: ChapterNarration | undefined): boolean => (status?.parts ?? 0) > 0;

/**
 * True when narrating the Chapter again has to make every passage anew. Only up-to-date audio needs that, for a new
 * take. A failed or outdated Chapter reuses the passages that are still right.
 */
export const needsNewTake = (status: ChapterNarration | undefined): boolean => status?.state === 'ready';

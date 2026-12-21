import { narrationApi, type ChapterStorage, type NarrationStorage } from '../api/narration';
import { useAsync, type AsyncState } from './useAsync';

/**
 * Disk use of a Book's narration (sizes for the Clear confirmations, and which Chapters hold files). It is
 * fetched on its own, never as part of the page load, and again whenever `refreshKey` changes (a job started
 * or ended, something was cleared).
 */
export function useNarrationStorage(bookId: string, refreshKey: string): AsyncState<NarrationStorage> & { reload: () => void } {
  return useAsync(() => narrationApi.storage(bookId), `storage:${bookId}:${refreshKey}`);
}

/** One Chapter's disk use, for the Chapter page: it reads only that Chapter's files, not the whole Book's cache. */
export function useChapterStorage(bookId: string, chapterId: string, refreshKey: string): AsyncState<ChapterStorage> & { reload: () => void } {
  return useAsync(() => narrationApi.chapterStorage(bookId, chapterId), `chapter-storage:${bookId}:${chapterId}:${refreshKey}`);
}

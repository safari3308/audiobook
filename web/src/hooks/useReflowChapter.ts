import { useEffect, useRef } from 'react';
import { booksApi, type ReflowChapter } from '../api/books';
import { useAsync } from './useAsync';

/**
 * Loads the text of a Chapter of the Reflow preview. `stale` says that it is not the text the breaks were found
 * in; `onStale` is then told once.
 */
export function useReflowChapter(bookId: string, chapter: ReflowChapter, onStale: () => void) {
  const key = `${chapter.chapter}:${chapter.version}`;
  // Only answers for this text: what went wrong with another Chapter is not shown under this one.
  const loaded = useAsync(() => booksApi.chapter(bookId, chapter.chapter), `reflow:${bookId}:${key}`, { keep: true });
  const ready = loaded.status === 'ready' ? loaded.data : null;
  // The second half of a Chapter's version is that of its text.
  const stale = ready !== null && ready.version.split('.')[1] !== chapter.version.slice(0, 16);
  const told = useRef('');
  useEffect(() => {
    if (!stale || told.current === key) return;
    told.current = key;
    onStale();
  }, [stale, key, onStale]);
  return { loaded, ready, stale };
}

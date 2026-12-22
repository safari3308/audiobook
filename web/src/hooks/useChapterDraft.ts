import { useCallback, useEffect, useState, useSyncExternalStore } from 'react';
import { booksApi } from '../api/books';
import { openSaver, pendingSaver, type Saver } from '../lib/saver';

interface Loaded {
  saver: Saver;
  /** Changes whenever the editor has to start over with another text. */
  generation: number;
}

/**
 * The saver of the open Chapter. Unsaved text from earlier wins over what the server has; otherwise the Chapter
 * is loaded. `reload` loads it again and keeps the editor when the text is the same.
 */
export function useChapterDraft(bookId: string, chapterId: string) {
  const [loaded, setLoaded] = useState<Loaded | null>(() => {
    const saver = pendingSaver(bookId, chapterId);
    return saver ? { saver, generation: 0 } : null;
  });
  const [error, setError] = useState('');
  const [request, setRequest] = useState(() => (pendingSaver(bookId, chapterId) ? 0 : 1));

  useEffect(() => {
    if (request === 0) return;
    let cancelled = false;
    booksApi
      .chapter(bookId, chapterId)
      .then((chapter) => {
        if (cancelled) return;
        setError('');
        setLoaded((was) => {
          const saver = openSaver(bookId, chapter, was?.saver);
          return saver === was?.saver ? { ...was } : { saver, generation: (was?.generation ?? 0) + 1 };
        });
      })
      .catch((err: unknown) => !cancelled && setError(err instanceof Error ? err.message : String(err)));
    return () => {
      cancelled = true;
    };
  }, [bookId, chapterId, request]);

  const reload = useCallback(() => setRequest((n) => n + 1), []);
  return { saver: loaded?.saver ?? null, generation: loaded?.generation ?? 0, error: loaded ? '' : error, reload };
}

const none = () => () => {};

/** The saver's state, which changes as it saves. */
export function useSaverState(saver: Saver) {
  return useSyncExternalStore(saver ? saver.subscribe : none, saver.snapshot);
}

import { useCallback, useEffect, useState, useSyncExternalStore } from 'react';
import { flushSync } from 'react-dom';
import { booksApi, type OpenChapter } from '../api/books';
import { isFrozen, onFreeze, openSaver, pendingSaver, replaceSaver, type Saver } from '../lib/saver';

interface Loaded {
  saver: Saver;
  /** Changes whenever the editor has to start over with another text. */
  generation: number;
}

/**
 * The saver of the open Chapter. Unsaved text from earlier wins over what the server has; otherwise the Chapter
 * is loaded. `reload` loads it again and keeps the editor when the text is the same; `error` says why that
 * failed, and the editor then stays as it was. `show` takes a text the server already answered with, and with
 * `givenUp` also over the unsaved text on the page.
 */
export function useChapterDraft(bookId: string, chapterId: string) {
  const [loaded, setLoaded] = useState<Loaded | null>(() => {
    const saver = pendingSaver(bookId, chapterId);
    return saver ? { saver, generation: 0 } : null;
  });
  const [error, setError] = useState('');
  const [request, setRequest] = useState(() => (pendingSaver(bookId, chapterId) ? 0 : 1));

  const show = useCallback(
    (chapter: OpenChapter, givenUp = false) => {
      setError('');
      // At once: no key may reach the old editor between choosing the saver and showing it.
      flushSync(() =>
        setLoaded((was) => {
          const saver = givenUp ? replaceSaver(bookId, chapter) : openSaver(bookId, chapter, was?.saver);
          return saver === was?.saver ? { ...was } : { saver, generation: (was?.generation ?? 0) + 1 };
        })
      );
    },
    [bookId]
  );

  useEffect(() => {
    if (request === 0) return;
    let cancelled = false;
    booksApi
      .chapter(bookId, chapterId)
      .then((chapter) => {
        if (!cancelled) show(chapter);
      })
      .catch((err: unknown) => !cancelled && setError(err instanceof Error ? err.message : String(err)));
    return () => {
      cancelled = true;
    };
  }, [bookId, chapterId, request, show]);

  const reload = useCallback(() => {
    setError('');
    setRequest((n) => n + 1);
  }, []);
  return { saver: loaded?.saver ?? null, generation: loaded?.generation ?? 0, error, reload, show };
}

/** Whether the Chapter is being removed, so its page takes no typing. */
export function useFrozen(bookId: string, chapterId: string) {
  return useSyncExternalStore(onFreeze, () => isFrozen(bookId, chapterId));
}

const none = () => () => {};

/** The saver's state, which changes as it saves. */
export function useSaverState(saver: Saver) {
  return useSyncExternalStore(saver ? saver.subscribe : none, saver.snapshot);
}

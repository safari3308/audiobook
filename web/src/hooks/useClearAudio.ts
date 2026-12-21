import { useCallback, useState } from 'react';
import { narrationApi, type Cleared } from '../api/narration';

interface Options {
  bookId: string;
  /** Called after every attempt, so the page reloads narration, sizes and the Book. */
  onChanged: () => void;
  onError: (message: string) => void;
}

/** The destructive narration actions of a Book. Each returns whether it worked; failures go to `onError`. */
export function useClearAudio({ bookId, onChanged, onError }: Options) {
  const [busy, setBusy] = useState(false);
  const run = useCallback(
    async (action: () => Promise<Cleared>) => {
      setBusy(true);
      onError('');
      let ok = true;
      try {
        await action();
      } catch (err) {
        ok = false;
        onError(err instanceof Error ? err.message : String(err));
      }
      onChanged();
      setBusy(false);
      return ok;
    },
    [onChanged, onError]
  );
  return {
    busy,
    clearAudio: useCallback(() => run(() => narrationApi.clearAudio(bookId)), [run, bookId]),
    clearCache: useCallback(() => run(() => narrationApi.clearCache(bookId)), [run, bookId]),
    clearChapter: useCallback((cid: string) => run(() => narrationApi.clearChapterAudio(bookId, cid)), [run, bookId]),
  };
}

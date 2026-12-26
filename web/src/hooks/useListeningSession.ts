import { useSyncExternalStore } from 'react';
import { listeningState, subscribeListening, type ListeningState, type SessionView } from '../lib/listeningSession';

/**
 * One value of the Listening Session. The reader is redrawn only when that value changes, so `select` must
 * answer the same object as long as nothing it reads has changed.
 */
export function useListening<T>(select: (state: ListeningState) => T): T {
  return useSyncExternalStore(subscribeListening, () => select(listeningState()));
}

export type ChapterSession = <T>(select: (view: SessionView) => T, otherwise: T) => T;

/**
 * Values of the session on this Chapter; `otherwise` while the session is not on it. The function returned
 * is a hook: call it at the top of the component, always in the same order.
 */
export function useChapterSessionOf(bookId: string, chapterId: string): ChapterSession {
  return function useChapterValue(select, otherwise) {
    return useListening(({ view }) => (view?.bookId === bookId && view.chapterId === chapterId ? select(view) : otherwise));
  };
}

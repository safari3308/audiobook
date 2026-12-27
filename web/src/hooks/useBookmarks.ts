import { useCallback, useEffect, useSyncExternalStore } from 'react';
import { useLingui } from '@lingui/react/macro';
import type { Bookmark } from '../api/bookmarks';
import {
  changeBookmark,
  MAX_PER_BOOK,
  onBookmarksRefused,
  shownBookmarks,
  subscribeBookmarks,
  syncBookmarks,
  takeRefusal,
  type Kept,
} from '../lib/bookmarks';
import { onReturn } from './useBookmarkFlush';
import { useStatus } from './useStatus';

type Word = 'added' | 'removed' | 'full' | 'failed';

/**
 * The Listener's Bookmarks of a Book, on all of their devices: loaded on opening the Book, when the device is
 * online again and when the app is seen again, with what was changed offline sent first. `status` says what
 * became of the last change; `problem` only when it did not go well.
 */
export function useBookmarks(bookId: string) {
  const { t } = useLingui();
  const bookmarks = useSyncExternalStore(subscribeBookmarks, () => shownBookmarks(bookId));
  const [word, say] = useStatus<Word>();

  useEffect(() => {
    const sync = () => void syncBookmarks(bookId, true);
    const tell = () => {
      if (takeRefusal(bookId)) say('full');
    };
    const unsubscribe = onBookmarksRefused(tell);
    tell();
    sync();
    const gone = onReturn(sync);
    return () => {
      unsubscribe();
      gone();
    };
  }, [bookId, say]);

  const change = useCallback(
    (add: boolean, bookmark: Bookmark): Kept => {
      const kept = changeBookmark(bookId, add, bookmark);
      say(kept === 'kept' ? (add ? 'added' : 'removed') : kept);
      if (kept === 'kept') void syncBookmarks(bookId, false);
      return kept;
    },
    [bookId, say]
  );
  const add = useCallback((bookmark: Bookmark) => change(true, bookmark), [change]);
  const remove = useCallback((bookmark: Bookmark) => change(false, bookmark), [change]);

  const words: Record<Word, string> = {
    added: t`Bookmarked`,
    removed: t`Bookmark removed`,
    full: t`This book has ${MAX_PER_BOOK} bookmarks. Remove one to add another.`,
    failed: t`The bookmark could not be changed on this device.`,
  };
  const status = word ? words[word] : '';
  return { bookmarks, add, remove, status, problem: word === 'full' || word === 'failed' ? status : '' };
}

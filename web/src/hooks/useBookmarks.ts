import { useCallback, useEffect, useState, useSyncExternalStore } from 'react';
import type { Bookmark } from '../api/bookmarks';
import { changeBookmark, onBookmarksRefused, shownBookmarks, subscribeBookmarks, syncBookmarks, type Kept } from '../lib/bookmarks';

/**
 * The Listener's Bookmarks of a Book, on all of their devices: loaded on opening the Book and when the device is
 * online again, with what was changed offline sent first.
 */
export function useBookmarks(bookId: string) {
  const bookmarks = useSyncExternalStore(subscribeBookmarks, () => shownBookmarks(bookId));
  // The server had no room for the last additions.
  const [refused, setRefused] = useState(false);

  useEffect(() => {
    const sync = () => void syncBookmarks(bookId, true);
    const undo = onBookmarksRefused((of) => {
      if (of === bookId) setRefused(true);
    });
    sync();
    window.addEventListener('online', sync);
    return () => {
      undo();
      window.removeEventListener('online', sync);
    };
  }, [bookId]);

  const change = useCallback(
    (add: boolean, bookmark: Bookmark): Kept => {
      setRefused(false);
      const kept = changeBookmark(bookId, add, bookmark);
      if (kept === 'kept') void syncBookmarks(bookId, false);
      return kept;
    },
    [bookId]
  );
  const add = useCallback((bookmark: Bookmark) => change(true, bookmark), [change]);
  const remove = useCallback((bookmark: Bookmark) => change(false, bookmark), [change]);
  return { bookmarks, add, remove, refused };
}

import { useEffect } from 'react';
import { flushBookmarks } from '../lib/bookmarks';

/** Calls `then` when the device is online again, and when the app is seen again: a phone may say only that. */
export function onReturn(then: () => void): () => void {
  const seen = () => {
    if (document.visibilityState === 'visible') then();
  };
  window.addEventListener('online', then);
  document.addEventListener('visibilitychange', seen);
  return () => {
    window.removeEventListener('online', then);
    document.removeEventListener('visibilitychange', seen);
  };
}

/** Sends the Bookmarks changed offline, whichever page is shown; `open` once the Listener is known. */
export function useBookmarkFlush(open: boolean) {
  useEffect(() => {
    if (!open) return;
    const flush = () => void flushBookmarks();
    flush();
    return onReturn(flush);
  }, [open]);
}

import { useMemo, useState } from 'react';
import type { Bookmark } from '../api/bookmarks';
import type { PublishedManifest } from '../api/library';
import { orderBookmarks, type PlacedBookmark } from '../lib/bookmarkPlace';
import { bookmarkId } from '../lib/bookmarks';

export interface BookmarkRow extends PlacedBookmark {
  id: string;
  /** Removed just now: the row stays, to take it back. */
  removed: boolean;
}

/** The list of a Book's Bookmarks with what was removed while it is open, so that it can be taken back. */
export function useBookmarkRows(manifest: PublishedManifest, bookmarks: Bookmark[]) {
  const [removed, setRemoved] = useState<Bookmark[]>([]);
  const rows = useMemo<BookmarkRow[]>(() => {
    const held = new Set(bookmarks.map(bookmarkId));
    const gone = removed.filter((b) => !held.has(bookmarkId(b)));
    return orderBookmarks(manifest, [...bookmarks, ...gone]).map((placed) => {
      const id = bookmarkId(placed.bookmark);
      return { ...placed, id, removed: !held.has(id) };
    });
  }, [manifest, bookmarks, removed]);
  return {
    rows,
    /** Forgets that one was removed: it has been taken back. */
    restore: (b: Bookmark) => setRemoved((all) => all.filter((x) => bookmarkId(x) !== bookmarkId(b))),
    /** Remembers one that has been removed. */
    keep: (b: Bookmark) => setRemoved((all) => [...all.filter((x) => bookmarkId(x) !== bookmarkId(b)), b]),
    forget: () => setRemoved([]),
  };
}

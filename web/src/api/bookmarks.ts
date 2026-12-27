import { ApiError } from './books';
import { SignInRequiredError } from './library';

/** What makes a Bookmark the one it is. `start` counts code points in the Sentence (ADR-0009). */
export interface BookmarkKey {
  chapterId: string;
  sentenceId: string;
  start: number;
  text: string;
}

export interface Bookmark extends BookmarkKey {
  /** Where the Sentence stood in the order of the text. */
  sentenceIndex: number;
  createdAt: string;
}

export interface BookmarkAnswer {
  bookmarks: Bookmark[];
  /** Additions over the limit of a Book. */
  refused?: BookmarkKey[];
}

async function answer(res: Response): Promise<BookmarkAnswer> {
  if (res.ok) return (await res.json()) as BookmarkAnswer;
  const message = `Request failed with status ${res.status}`;
  if (res.status === 401) throw new SignInRequiredError(message);
  throw new ApiError(res.status, message);
}

const url = (bookId: string) => `/api/bookmarks/${encodeURIComponent(bookId)}`;

export const bookmarksApi = {
  list: async (bookId: string) => answer(await fetch(url(bookId))),
  change: async (bookId: string, add: Bookmark[], remove: BookmarkKey[]) =>
    answer(await fetch(url(bookId), { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ add, remove }) })),
};

// The Bookmarks of this Listener on this device (spec 035): per Book, the list the server last gave and the
// changes that wait to be sent. What is shown is the list with those changes applied.
import { bookmarksApi, type Bookmark, type BookmarkKey } from '../api/bookmarks';
import { ApiError } from '../api/books';
import { listenerMark } from './progress';

export const MAX_PER_BOOK = 500;
/** How many changes one request takes. */
export const SEND_MAX = 50;

const listKey = (bookId: string) => `audiobook.bookmarks.${bookId}`;
const queueKey = (bookId: string) => `audiobook.bookmarkQueue.${bookId}`;

/** The newest change of one Bookmark that the server has not taken. */
interface Change {
  add: boolean;
  bookmark: Bookmark;
}
type Queue = Record<string, Change>;

export const bookmarkId = (b: BookmarkKey) => JSON.stringify([b.chapterId, b.sentenceId, b.start, b.text]);

function parse<T>(raw: string | null, otherwise: T): T {
  try {
    return (JSON.parse(raw ?? 'null') as T | null) ?? otherwise;
  } catch {
    return otherwise;
  }
}
const readQueue = (bookId: string) => parse<Queue>(localStorage.getItem(queueKey(bookId)), {});

const listeners = new Set<() => void>();
const refusals = new Set<() => void>();
/** Books with a refusal nobody has been told of, and whose Listener it was. */
const untold = new Map<string, string>();
const notify = () => listeners.forEach((l) => l());

export function subscribeBookmarks(listener: () => void): () => void {
  listeners.add(listener);
  // Another tab changed them.
  window.addEventListener('storage', listener);
  return () => {
    listeners.delete(listener);
    window.removeEventListener('storage', listener);
  };
}

/** Told when the server had no room for an addition; `takeRefusal` says of which Book. */
export function onBookmarksRefused(refused: () => void): () => void {
  refusals.add(refused);
  return () => void refusals.delete(refused);
}

/** Whether the Listener has yet to hear that an addition to this Book was refused. */
export function takeRefusal(bookId: string): boolean {
  const of = untold.get(bookId);
  untold.delete(bookId);
  return of === listenerMark();
}

const cache = new Map<string, { list: string | null; queue: string | null; shown: Bookmark[] }>();

/** The Bookmarks of a Book as the Listener knows them. The same array as long as nothing has changed. */
export function shownBookmarks(bookId: string): Bookmark[] {
  const list = localStorage.getItem(listKey(bookId));
  const queue = localStorage.getItem(queueKey(bookId));
  const hit = cache.get(bookId);
  if (hit && hit.list === list && hit.queue === queue) return hit.shown;
  const all = new Map(parse<Bookmark[]>(list, []).map((b) => [bookmarkId(b), b]));
  for (const [id, change] of Object.entries(parse<Queue>(queue, {}))) {
    if (!change.add) all.delete(id);
    // What the server has keeps its earlier time.
    else if (!all.has(id)) all.set(id, change.bookmark);
  }
  const shown = [...all.values()];
  cache.set(bookId, { list, queue, shown });
  return shown;
}

function write(key: string, value: unknown): boolean {
  try {
    if (value === null) localStorage.removeItem(key);
    else localStorage.setItem(key, JSON.stringify(value));
    return true;
  } catch {
    return false;
  }
}

const writeQueue = (bookId: string, queue: Queue) => write(queueKey(bookId), Object.keys(queue).length ? queue : null);

export type Kept = 'kept' | 'full' | 'failed';

/** Queues one addition or removal; it takes the place of an earlier change of the same Bookmark. */
export function changeBookmark(bookId: string, add: boolean, bookmark: Bookmark): Kept {
  const id = bookmarkId(bookmark);
  const shown = shownBookmarks(bookId);
  if (add && shown.length >= MAX_PER_BOOK && !shown.some((b) => bookmarkId(b) === id)) return 'full';
  if (!writeQueue(bookId, { ...readQueue(bookId), [id]: { add, bookmark } })) return 'failed';
  notify();
  return 'kept';
}

/** Takes out of the queue what was sent, unless it has been changed again meanwhile. False when it cannot. */
function settle(bookId: string, sent: [string, Change][]): boolean {
  const queue = readQueue(bookId);
  for (const [id, change] of sent) {
    if (JSON.stringify(queue[id]) === JSON.stringify(change)) delete queue[id];
  }
  return writeQueue(bookId, queue);
}

// One request per Book at a time.
const chains = new Map<string, Promise<void>>();

/** Sends what waits, and with `load` fetches the list when nothing was sent. It never fails: what was not sent stays. */
export function syncBookmarks(bookId: string, load: boolean): Promise<void> {
  const mark = listenerMark();
  const job = () => sync(bookId, load, mark).catch(() => undefined);
  const run = (chains.get(bookId) ?? Promise.resolve()).then(job);
  chains.set(bookId, run);
  return run;
}

/** Sends what waits of every Book, also of those that are not open. */
export async function flushBookmarks(): Promise<void> {
  const prefix = queueKey('');
  const books = Object.keys(localStorage).filter((key) => key.startsWith(prefix));
  await Promise.all(books.map((key) => syncBookmarks(key.slice(prefix.length), false)));
}

async function sync(bookId: string, load: boolean, mark: string) {
  // Asked after every wait: nothing of a Listener who has signed out may be sent or left behind.
  const gone = () => mark !== listenerMark();
  let told = false;
  let size = SEND_MAX;
  while (!gone()) {
    const sent = Object.entries(readQueue(bookId)).slice(0, size);
    if (sent.length === 0) break;
    const changes = sent.map(([, c]) => c);
    try {
      const answer = await bookmarksApi.change(
        bookId,
        changes.filter((c) => c.add).map((c) => c.bookmark),
        changes.filter((c) => !c.add).map(({ bookmark: { chapterId, sentenceId, start, text } }) => ({ chapterId, sentenceId, start, text }))
      );
      if (gone()) return;
      // What the server took leaves the queue also when its list cannot be kept: sent again later, it would undo
      // what other devices did since. The queue goes first, which makes room.
      const settled = settle(bookId, sent);
      told = write(listKey(bookId), answer.bookmarks);
      if (answer.refused?.length) {
        untold.set(bookId, mark);
        refusals.forEach((r) => r());
      }
      notify();
      if (!settled) return;
    } catch (err) {
      // A change the server will never take must not hold back those behind it. Anything else is tried later.
      if (gone() || !(err instanceof ApiError && err.status === 400)) return;
      // One by one, to find which of them it is.
      if (sent.length > 1) size = 1;
      else if (!settle(bookId, sent)) return;
      else notify();
    }
  }
  if (!load || told || gone()) return;
  const before = localStorage.getItem(listKey(bookId));
  const { bookmarks } = await bookmarksApi.list(bookId);
  // Another tab has written a newer list meanwhile.
  if (gone() || localStorage.getItem(listKey(bookId)) !== before) return;
  write(listKey(bookId), bookmarks);
  notify();
}

/** Forgets requests under way; for tests. */
export function resetBookmarks() {
  chains.clear();
  cache.clear();
  untold.clear();
}

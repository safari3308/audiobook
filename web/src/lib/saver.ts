// Saving a Chapter while it is typed. A saver belongs to a Chapter, not to a page: unsaved text stays with it
// when the author opens something else, and it keeps trying until the server has the text.
import { ApiError, booksApi, type OpenChapter, type TextSave } from '../api/books';
import { draftKey, draftOf, hasText, payloadOf, savedAs, titled, type Draft } from './editorText';

/** Wait after the last key, the longest wait while typing goes on, and the pause before another try. */
export const DEBOUNCE = 1000;
export const MAX_WAIT = 10_000;
export const RETRY = 2000;
const COMPOSING = 300;

export type SaveState =
  | 'saved'
  | 'saving' // waiting for the pause or for the answer
  | 'retrying' // a save failed
  | 'empty' // a Chapter with no text is not saved
  | 'conflict' // changed elsewhere; the author chooses
  | 'refused' // the server will not take this text
  | 'gone'; // the Chapter no longer exists

export interface SaverApi {
  save: (payload: TextSave) => Promise<OpenChapter>;
  keep: (payload: TextSave) => Promise<void>;
  load: () => Promise<OpenChapter>;
}

export interface SaverSnapshot {
  state: SaveState;
  /** Why the last save was not taken. */
  message: string;
  /** The text saved elsewhere, in a conflict. */
  other?: OpenChapter;
  /** True once the text was changed since this saver was made. */
  touched: boolean;
}

export class Saver {
  draft: Draft;
  /** The Chapter as the server last had it. */
  chapter: OpenChapter;
  /** True while an input method is composing: nothing is sent then. */
  composing: () => boolean = () => false;
  /** The heading that "Read title aloud" took out of the text, and the title line left in its place. */
  heading?: { text: string; line: string };
  private savedKey: string;
  private lastLine: string;
  private snap: SaverSnapshot = { state: 'saved', message: '', touched: false };
  private listeners = new Set<() => void>();
  private timer: number | undefined;
  private since: number | null = null;
  private inflight: Promise<void> | null = null;
  /** Saves that were sent and never answered: the server may have them. */
  private unanswered: TextSave[] = [];
  private keepNext = false;
  private disposed = false;

  constructor(
    private readonly api: SaverApi,
    chapter: OpenChapter,
    private readonly onSaved: () => void = () => {},
    private readonly onState: () => void = () => {}
  ) {
    this.chapter = chapter;
    this.draft = draftOf(chapter);
    this.savedKey = draftKey(this.draft);
    this.lastLine = this.draft.title;
  }

  snapshot = () => this.snap;
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  };
  private set(next: Partial<SaverSnapshot>) {
    const merged = { ...this.snap, ...next };
    if (merged.state === this.snap.state && merged.message === this.snap.message && merged.other === this.snap.other && merged.touched === this.snap.touched) return;
    this.snap = merged;
    this.listeners.forEach((l) => l());
    this.onState();
  }

  /** The server has not confirmed this text. */
  dirty = () => this.inflight !== null || this.remaining();

  /** The last title line that was not empty; an empty line is not saved. */
  lastTitle = () => this.lastLine;

  edit(draft: Draft) {
    this.draft = draft;
    if (draft.title.trim() !== '') this.lastLine = draft.title;
    const changed = this.remaining();
    if (changed) this.set({ touched: true });
    if (this.snap.state === 'conflict' || this.snap.state === 'gone') return;
    if (!changed) {
      // Taken back before it was sent. A save on its way is followed by another when it returns.
      this.since = null;
      this.stop();
      if (!this.inflight) this.set({ state: 'saved', message: '' });
      return;
    }
    // A failing save keeps its own pace; typing does not hurry it.
    if (this.snap.state === 'retrying' && this.timer !== undefined) return;
    if (this.snap.state !== 'retrying') this.set({ state: 'saving', message: '' });
    this.schedule();
  }

  private stop() {
    window.clearTimeout(this.timer);
    this.timer = undefined;
  }

  private later(wait: number) {
    this.stop();
    if (this.disposed) return;
    this.timer = window.setTimeout(() => {
      this.timer = undefined;
      void this.send(false);
    }, wait);
  }

  private schedule() {
    this.since ??= Date.now();
    this.later(Math.max(0, Math.min(DEBOUNCE, this.since + MAX_WAIT - Date.now())));
  }

  /** One save at a time; a change during a save starts the next one afterwards. */
  private send(now: boolean): Promise<void> {
    if (this.inflight) return this.inflight;
    if (this.disposed || this.snap.state === 'conflict' || this.snap.state === 'gone') return Promise.resolve();
    if (!now && this.composing()) {
      this.later(COMPOSING);
      return Promise.resolve();
    }
    this.stop();
    this.since = null;
    if (!this.remaining()) {
      this.set({ state: 'saved', message: '' });
      return Promise.resolve();
    }
    if (!hasText(this.draft)) {
      this.set({ state: 'empty', message: '' });
      return Promise.resolve();
    }
    const payload = payloadOf(this.draft, this.chapter.version, this.lastLine, this.keepNext);
    const key = draftKey({ title: payload.title, readAloud: payload.readAloud, paragraphs: payload.paragraphs });
    if (this.snap.state !== 'retrying') this.set({ state: 'saving', message: '' });
    this.inflight = this.api
      .save(payload)
      .then((chapter) => this.accept(chapter, key))
      .catch((err: unknown) => this.fail(err, payload))
      .finally(() => {
        this.inflight = null;
        if (this.snap.state === 'saving' && this.timer === undefined) {
          if (this.remaining()) this.schedule();
          else this.set({ state: 'saved', message: '' });
        }
      });
    return this.inflight;
  }

  /**
   * The one comparison with the saved text: an empty title line counts as the title that stays. While a save is
   * unanswered, what the server holds is not known, so nothing counts as saved, also a change taken back.
   */
  private remaining() {
    return this.unanswered.length > 0 || draftKey(titled(this.draft, this.lastLine)) !== this.savedKey;
  }

  private accept(chapter: OpenChapter, key: string) {
    this.chapter = chapter;
    this.savedKey = key;
    this.unanswered = [];
    this.keepNext = false;
    this.set({ state: 'saving', message: '', other: undefined });
    this.onSaved();
  }

  private fail(err: unknown, payload: TextSave) {
    const status = err instanceof ApiError ? err.status : 0;
    const message = err instanceof Error ? err.message : String(err);
    const current = err instanceof ApiError ? err.current : undefined;
    const foreign = err instanceof ApiError && err.foreign;
    if (status === 409 && current) {
      // Our own save, whose answer was lost, is no other text.
      if (this.unanswered.some((s) => savedAs(s, current))) {
        this.unanswered = [];
        this.chapter = current;
        this.savedKey = draftKey(draftOf(current));
        this.set({ state: 'saving', message: '' });
        this.onSaved();
        this.later(0);
        return;
      }
      this.set({ state: 'conflict', message, other: current });
    } else if (status === 404 && !foreign) {
      // Only Studio knows that a Chapter is gone: a proxy's 404 is a passing fault.
      this.set({ state: 'gone', message });
    } else if (status === 400 || status === 413) {
      this.set({ state: 'refused', message });
    } else {
      // "Sign in required" is an answer: the server did not take this text. Listing it would push out a save
      // whose answer was really lost, while the session stays ended.
      if (status !== 401 && !(status === 404 && foreign)) this.unanswered = [...this.unanswered.slice(-4), payload];
      this.set({ state: 'retrying', message });
      this.later(RETRY);
    }
  }

  /** Saves at once. Resolves to whether the server has the text now. */
  async flush(): Promise<boolean> {
    for (let attempt = 0; attempt < 3; attempt++) {
      if (this.inflight) await this.inflight;
      if (this.snap.state === 'conflict' || this.snap.state === 'gone') return false;
      if (!this.remaining()) return true;
      await this.send(true);
      const state: SaveState = this.snap.state;
      if (state !== 'saved' && state !== 'saving') return false;
    }
    return !this.remaining();
  }

  /** In a conflict: the author's text wins, and the other one is kept as a Version. */
  keepMine() {
    const other = this.snap.other;
    if (!other) return;
    this.chapter = other;
    this.keepNext = true;
    this.set({ state: 'saving', message: '', other: undefined });
    void this.send(true);
  }

  /**
   * In a conflict: the other text wins, after the author's own is kept as a Version. Answers the other text as it
   * is now, for the caller to show with a new saver; null when more was typed meanwhile, which is not kept yet,
   * or when the choice was made already.
   */
  async useOther(): Promise<OpenChapter | null> {
    const other = this.snap.other;
    if (!other) return null;
    const mine = draftKey(this.draft);
    if (hasText(this.draft)) await this.api.keep(payloadOf(this.draft, other.version, this.lastLine));
    // The other side may have saved again since the save that was refused.
    const now = await this.api.load();
    return !this.disposed && this.snap.other === other && draftKey(this.draft) === mine ? now : null;
  }

  /** Ends the saver: its Chapter is gone or its text is loaded anew. */
  dispose() {
    this.disposed = true;
    this.stop();
    this.listeners.clear();
  }
}

// The savers of the Studio, by Book and Chapter.
const savers = new Map<string, Saver>();
const bookListeners = new Map<string, Set<() => void>>();
const stateListeners = new Map<string, Set<() => void>>();
// Counts, by Chapter, the texts the server confirmed, so an answer that was asked for before is known as old.
const marks = new Map<string, number>();
let asking = false;

const keyOf = (bookId: string, chapterId: string) => `${bookId}/${chapterId}`;
/** Taken before a Chapter is asked for: when it differs at the answer, the answer is older than what was saved. */
export const markOf = (bookId: string, chapterId: string) => marks.get(keyOf(bookId, chapterId)) ?? 0;
const confirmed = (key: string) => marks.set(key, (marks.get(key) ?? 0) + 1);
const ofBook = (bookId: string) => [...savers].filter(([k]) => k.startsWith(`${bookId}/`)).map(([, s]) => s);

export const unsaved = () => [...savers.values()].some((s) => s.dirty());

const live = () => [...savers.values()].filter((s) => s.snapshot().state !== 'gone');

/** Whether any Book holds typed text the server does not have and could still take. */
export const unsavedAnywhere = () => live().some((s) => s.dirty());

/** Saves what was typed in every Book, before signing out. Answers false when some text is not saved. */
export async function flushAll(): Promise<boolean> {
  await Promise.all(live().map((s) => s.flush()));
  return !unsavedAnywhere();
}

/** Reloading or closing the tab would lose unsaved text, so the browser asks first. */
function askBeforeUnload(e: BeforeUnloadEvent) {
  if (unsaved()) e.preventDefault();
}

/** The saver that still holds text the server does not have. */
export function pendingSaver(bookId: string, chapterId: string): Saver | null {
  const saver = savers.get(keyOf(bookId, chapterId));
  return saver && saver.dirty() ? saver : null;
}

/**
 * The Chapter's saver: the one with unsaved text, else a new one for the Chapter as just loaded. `shown` is kept
 * when the loaded text is the one it has, so loading again does not disturb the editor. This is the only way a
 * saver on screen is replaced, and never one with unsaved text: something else rewriting the Chapter leaves
 * that saver alive, and its next save asks which text to keep.
 */
export function openSaver(bookId: string, chapter: OpenChapter, shown?: Saver): Saver {
  const pending = pendingSaver(bookId, chapter.id);
  if (pending) return pending;
  if (shown && savers.get(keyOf(bookId, chapter.id)) === shown && shown.chapter.version === chapter.version) {
    shown.chapter = chapter;
    return shown;
  }
  return replaceSaver(bookId, chapter);
}

/** A new saver for the Chapter as given, also over unsaved text: only for a text the author gave up. */
export function replaceSaver(bookId: string, chapter: OpenChapter): Saver {
  const key = keyOf(bookId, chapter.id);
  const before = savers.get(key);
  before?.dispose();
  if (before && before.chapter.version !== chapter.version) confirmed(key);
  const state = () => stateListeners.get(bookId)?.forEach((l) => l());
  const saver = new Saver(
    {
      save: (p) => booksApi.saveText(bookId, chapter.id, p),
      keep: (p) => booksApi.keepVersion(bookId, chapter.id, p),
      load: () => booksApi.chapter(bookId, chapter.id),
    },
    chapter,
    () => {
      confirmed(key);
      bookListeners.get(bookId)?.forEach((l) => l());
    },
    state
  );
  saver.heading = before?.heading;
  savers.set(key, saver);
  if (!asking) {
    asking = true;
    window.addEventListener('beforeunload', askBeforeUnload);
  }
  if (before) state();
  return saver;
}

// Chapters about to be removed: nothing may be typed into them, because it would have nowhere to go.
const frozen = new Set<string>();
const freezeListeners = new Set<() => void>();
const changed = () => freezeListeners.forEach((l) => l());

/** Makes a Chapter's page read-only while it is removed. Call the result when it was not removed after all. */
export function freeze(bookId: string, chapterId: string): () => void {
  const key = keyOf(bookId, chapterId);
  frozen.add(key);
  changed();
  return () => {
    frozen.delete(key);
    changed();
  };
}

export const isFrozen = (bookId: string, chapterId: string) => frozen.has(keyOf(bookId, chapterId));
export function onFreeze(listener: () => void) {
  freezeListeners.add(listener);
  return () => void freezeListeners.delete(listener);
}

/** Whether anything typed in the Book is not saved yet. */
export const unsavedIn = (bookId: string) => ofBook(bookId).some((s) => s.dirty() && s.snapshot().state !== 'gone');

/** The Book is gone, and with it what was typed in it. */
export function dropBook(bookId: string) {
  for (const key of [...savers.keys()]) if (key.startsWith(`${bookId}/`)) dropSaver(bookId, key.slice(bookId.length + 1));
}

export function dropSaver(bookId: string, chapterId: string) {
  savers.get(keyOf(bookId, chapterId))?.dispose();
  savers.delete(keyOf(bookId, chapterId));
}

/**
 * Removes a Chapter from the Book: its page takes no typing meanwhile, `save` puts what the removal needs on the
 * server, and only then `remove` runs. Answers false when the save failed, and throws what `remove` threw.
 */
export async function removeChapter(bookId: string, chapterId: string, save: () => Promise<boolean>, remove: () => Promise<unknown>): Promise<boolean> {
  const thaw = freeze(bookId, chapterId);
  try {
    if (!(await save())) {
      thaw();
      return false;
    }
    await remove();
  } catch (err) {
    thaw();
    throw err;
  }
  dropSaver(bookId, chapterId);
  return true;
}

/** Called after any Chapter of the Book was saved. */
export function onBookSaved(bookId: string, listener: () => void) {
  const set = bookListeners.get(bookId) ?? new Set();
  bookListeners.set(bookId, set);
  set.add(listener);
  return () => void set.delete(listener);
}

/** Called when a saver of the Book changes its state or is replaced. */
export function onBookState(bookId: string, listener: () => void) {
  const set = stateListeners.get(bookId) ?? new Set();
  stateListeners.set(bookId, set);
  set.add(listener);
  return () => void set.delete(listener);
}

/**
 * Saves what was typed in the Book, before something that needs it. Answers the Chapters that could not be
 * saved. A Chapter that no longer exists has nothing to save to, and one set to Leave out with no text takes part
 * in nothing: neither counts. A Text only Chapter does count, because its text is published.
 */
export async function flushBook(bookId: string, needed: (chapterId: string) => boolean = () => true, publishedNowhere: (chapterId: string) => boolean = () => false): Promise<string[]> {
  const prefix = `${bookId}/`;
  const list = [...savers].filter(([k]) => k.startsWith(prefix)).map(([k, saver]) => ({ id: k.slice(prefix.length), saver }));
  const results = await Promise.all(
    list
      .filter(({ id, saver }) => needed(id) && saver.snapshot().state !== 'gone')
      .map(async ({ id, saver }) => ((await saver.flush()) || (saver.snapshot().state === 'empty' && publishedNowhere(id)) ? '' : id))
  );
  return results.filter(Boolean);
}

/** Forgets every saver with what it holds: after the author chose to lose it, and between tests. */
export function resetSavers() {
  savers.forEach((s) => s.dispose());
  savers.clear();
  bookListeners.clear();
  stateListeners.clear();
  marks.clear();
  frozen.clear();
}

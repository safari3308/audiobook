// Saving a Chapter while it is typed. A saver belongs to a Chapter, not to a page: unsaved text stays with it
// when the author opens something else, and it keeps trying until the server has the text.
import { ApiError, booksApi, type OpenChapter, type TextSave } from '../api/books';
import { draftKey, draftOf, hasText, payloadOf, savedAs, type Draft } from './editorText';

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
    private readonly onSaved: () => void = () => {}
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
  }

  /** The server does not have this text. */
  dirty = () => this.inflight !== null || draftKey(this.draft) !== this.savedKey;

  /** The last title line that was not empty; an empty line is not saved. */
  lastTitle = () => this.lastLine;

  edit(draft: Draft) {
    this.draft = draft;
    if (draft.title.trim() !== '') this.lastLine = draft.title;
    const changed = draftKey(draft) !== this.savedKey;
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
    if (draftKey(this.draft) === this.savedKey) {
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
        // An empty title line is saved as the last title, which leaves nothing more to do.
        if (this.snap.state === 'saving' && this.timer === undefined) {
          if (this.remaining()) this.schedule();
          else this.set({ state: 'saved', message: '' });
        }
      });
    return this.inflight;
  }

  private remaining() {
    const title = this.draft.title.trim() === '' ? this.lastLine : this.draft.title;
    return draftKey({ ...this.draft, title }) !== this.savedKey;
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
    if (status === 409 && current) {
      // Our own save, whose answer was lost, is no other text.
      if (this.unanswered.some((s) => savedAs(s, current))) {
        this.unanswered = [];
        this.chapter = current;
        this.set({ state: 'saving', message: '' });
        this.later(0);
        return;
      }
      this.set({ state: 'conflict', message, other: current });
    } else if (status === 404) {
      this.set({ state: 'gone', message });
    } else if (status === 400 || status === 413) {
      this.set({ state: 'refused', message });
    } else {
      this.unanswered = [...this.unanswered.slice(-4), payload];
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

  /** In a conflict: the other text wins, after the author's own is kept as a Version. */
  async useOther(): Promise<OpenChapter | null> {
    const other = this.snap.other;
    if (!other) return null;
    if (hasText(this.draft)) await this.api.keep(payloadOf(this.draft, other.version, this.lastLine));
    this.stop();
    this.chapter = other;
    this.draft = draftOf(other);
    this.savedKey = draftKey(this.draft);
    this.lastLine = this.draft.title;
    this.unanswered = [];
    this.set({ state: 'saved', message: '', other: undefined });
    return other;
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
let asking = false;

const keyOf = (bookId: string, chapterId: string) => `${bookId}/${chapterId}`;
const ofBook = (bookId: string) => [...savers].filter(([k]) => k.startsWith(`${bookId}/`)).map(([, s]) => s);

export const unsaved = () => [...savers.values()].some((s) => s.dirty());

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
 * when the loaded text is the one it has, so loading again does not disturb the editor.
 */
export function openSaver(bookId: string, chapter: OpenChapter, shown?: Saver): Saver {
  const key = keyOf(bookId, chapter.id);
  const pending = pendingSaver(bookId, chapter.id);
  if (pending) return pending;
  if (shown && savers.get(key) === shown && shown.chapter.version === chapter.version) {
    shown.chapter = chapter;
    return shown;
  }
  savers.get(key)?.dispose();
  const saver = new Saver(
    {
      save: (p) => booksApi.saveText(bookId, chapter.id, p),
      keep: (p) => booksApi.keepVersion(bookId, chapter.id, p),
    },
    chapter,
    () => bookListeners.get(bookId)?.forEach((l) => l())
  );
  savers.set(key, saver);
  if (!asking) {
    asking = true;
    window.addEventListener('beforeunload', askBeforeUnload);
  }
  return saver;
}

/** Whether anything typed in the Book is not saved yet. */
export const unsavedIn = (bookId: string) => ofBook(bookId).some((s) => s.dirty() && s.snapshot().state !== 'gone');

/** The Book is gone, and with it what was typed in it. */
export function dropBook(bookId: string) {
  for (const key of [...savers.keys()]) if (key.startsWith(`${bookId}/`)) dropSaver(bookId, key.slice(bookId.length + 1));
}

/**
 * After something else rewrote the Chapter: forget its saver so the new text is shown. Text typed while that
 * ran is not thrown away: its saver stays, and its next save asks which text to keep.
 */
export function releaseSaver(bookId: string, chapterId: string) {
  if (!pendingSaver(bookId, chapterId)) dropSaver(bookId, chapterId);
}

export function dropSaver(bookId: string, chapterId: string) {
  savers.get(keyOf(bookId, chapterId))?.dispose();
  savers.delete(keyOf(bookId, chapterId));
}

/** Called after any Chapter of the Book was saved. */
export function onBookSaved(bookId: string, listener: () => void) {
  const set = bookListeners.get(bookId) ?? new Set();
  bookListeners.set(bookId, set);
  set.add(listener);
  return () => void set.delete(listener);
}

/**
 * Saves everything typed in the Book, before something that needs it. False when a Chapter could not be saved.
 * A Chapter that no longer exists has nothing to save to and does not count.
 */
export async function flushBook(bookId: string): Promise<boolean> {
  const results = await Promise.all(ofBook(bookId).map((s) => (s.snapshot().state === 'gone' ? true : s.flush())));
  return results.every(Boolean);
}

/** For tests: forget every saver. */
export function resetSavers() {
  savers.forEach((s) => s.dispose());
  savers.clear();
  bookListeners.clear();
}

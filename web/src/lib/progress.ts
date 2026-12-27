import { ApiError } from '../api/books';
import { SignInRequiredError, type ChapterRef, type TimedSentence } from '../api/library';
import { progressApi, type Place, type Progress } from '../api/progress';
import { locate, partOffsets } from './playback';

const DEVICE_KEY = 'audiobook.device';
const revKey = (bookId: string) => `audiobook.rev.${bookId}`;
const pendingKey = (bookId: string) => `audiobook.pending.${bookId}`;
const placeKey = (bookId: string) => `audiobook.place.${bookId}`;

/** A short label for this device, kept so another device can say who moved the place. */
export function deviceLabel(): string {
  let label = localStorage.getItem(DEVICE_KEY);
  if (!label) {
    const ua = navigator.userAgent;
    const kind = /iPhone|iPad/.test(ua) ? 'iPhone' : /Android/.test(ua) ? 'Android' : /Mac/.test(ua) ? 'Mac' : /Windows/.test(ua) ? 'Windows' : 'Browser';
    label = `${kind} ${Math.random().toString(36).slice(2, 6)}`;
    localStorage.setItem(DEVICE_KEY, label);
  }
  return label;
}

export const readRevision = (bookId: string) => Number(localStorage.getItem(revKey(bookId)) ?? 0) || 0;
export const writeRevision = (bookId: string, revision: number) => localStorage.setItem(revKey(bookId), String(revision));

export interface Pending {
  stopped?: Place;
  interaction?: Place;
}

/** What is remembered of a Book. The revision is that of the server's record, absent for places made here. */
interface Remembered extends Pending {
  revision?: number;
}

function readStored(key: string): Remembered | null {
  try {
    const v = JSON.parse(localStorage.getItem(key) ?? 'null') as Remembered | null;
    return v && (v.stopped || v.interaction) ? v : null;
  } catch {
    return null;
  }
}

export const readPending = (bookId: string) => readStored(pendingKey(bookId));

/** The last places this device knows of a Book, for when the server cannot say; a queued place is newer. */
export function lastPlaces(bookId: string): Pending | null {
  const { stopped, interaction }: Pending = { ...readStored(placeKey(bookId)), ...readPending(bookId) };
  return stopped || interaction ? { ...(stopped && { stopped }), ...(interaction && { interaction }) } : null;
}

/** The server's record as far as a tap needs it. */
export type SeenRecord = Pick<Progress, 'revision' | 'stopped' | 'interaction'>;

/**
 * The record the remembered places are from, for a tap on them to take its revision along; null when a place
 * waits to be sent, or the places were not the server's.
 */
export function rememberedRecord(bookId: string): SeenRecord | null {
  if (readPending(bookId)) return null;
  const known = readStored(placeKey(bookId));
  return known?.revision === undefined ? null : { revision: known.revision, stopped: known.stopped, interaction: known.interaction };
}

/** Whether two records put the Listener in the same places. */
function samePlaces(a: Pending, b: Pending): boolean {
  const same = (x?: Place, y?: Place) => x?.chapterId === y?.chapterId && x?.part === y?.part && x?.offset === y?.offset;
  return same(a.stopped, b.stopped) && same(a.interaction, b.interaction);
}

/**
 * A newer record the Listener need not be asked about: it has no place (the server was reset), this device wrote
 * it (the answer to a save was lost), or it holds what they were shown when they chose to be here. That it wrote
 * the record counts only while it still remembers taking part: a sign-out forgets that, and keeps the label.
 */
const nothingToChoose = (bookId: string, record: Progress, shown?: Pending) =>
  (!record.stopped && !record.interaction) ||
  (record.device === deviceLabel() && readRevision(bookId) > 0) ||
  (shown !== undefined && samePlaces(record, shown));

function writePlaces(bookId: string, places: Remembered) {
  try {
    localStorage.setItem(placeKey(bookId), JSON.stringify(places));
  } catch {
    // A full storage loses the memory of the place, never the save itself.
  }
}

/**
 * Remembers what is being saved; a missing place leaves the known one, as on the server. A place made here is no
 * record's, so no revision stays with it.
 */
function rememberSaved(bookId: string, patch: Pending) {
  const { stopped, interaction }: Pending = { ...readStored(placeKey(bookId)), ...patch };
  writePlaces(bookId, { stopped, interaction });
}

/** Remembers the server's record, which is complete. One without places says nothing. */
function rememberAnswer(bookId: string, revision: number, { stopped, interaction }: Pending) {
  if (stopped || interaction) writePlaces(bookId, { stopped, interaction, revision });
}

/** Where this device is now, from the Chapter time and the active Sentence. */
export function placeAt(chapter: ChapterRef, time: number, sentences: TimedSentence[], activeIdx: number): Place {
  const at = locate(chapter.parts, time);
  const sentence = activeIdx >= 0 ? sentences[activeIdx] : undefined;
  return {
    chapterId: chapter.id,
    part: chapter.parts[at.part]?.index ?? 1,
    offset: Math.round(at.time * 10) / 10,
    sentenceId: sentence?.id,
    sentenceIndex: Math.max(0, activeIdx),
  };
}

/**
 * Chapter time for a stored Place, tolerating a republished Chapter: the exact offset when the Sentence
 * is unchanged, the Sentence start when only the audio moved, the same Sentence index (clamped) when
 * the Sentence is gone, and the raw Part offset when no Sentences are known.
 */
export function resolvePlace(place: Place, chapter: ChapterRef, sentences: TimedSentence[]): number {
  const offsets = partOffsets(chapter.parts);
  const partAt = Math.max(0, chapter.parts.findIndex((p) => p.index === place.part));
  const raw = (offsets[partAt] ?? 0) + Math.min(place.offset, chapter.parts[partAt]?.durationSeconds ?? place.offset);
  // A place saved before any Sentence was active has no Sentence to anchor to: the offset is all there is.
  if (sentences.length === 0 || !place.sentenceId) return raw;
  const found = sentences.find((s) => s.id === place.sentenceId);
  if (found) return raw >= found.start && raw <= found.end ? raw : found.start;
  return sentences[Math.min(place.sentenceIndex, sentences.length - 1)].start;
}

const LISTENER_KEY = 'audiobook.listener';
const LOCAL_PREFIXES = ['audiobook.rev.', 'audiobook.pending.', 'audiobook.place.', 'audiobook.spot.', 'audiobook.bookmarks.', 'audiobook.bookmarkQueue.'];
// Counts the clearings, so that an answer that arrives later does not bring a forgotten place back. The count in
// the storage also tells of a clearing in another tab.
const CLEARED_KEY = 'audiobook.cleared';
let cleared = 0;

/** Changes whenever what belongs to the Listener is cleared; for what must not outlive them. */
export const listenerMark = () => `${cleared}:${localStorage.getItem(CLEARED_KEY) ?? ''}`;

/** Forgets queued and known places and revisions, which belong to one Listener. */
export function clearLocalProgress() {
  cleared++;
  for (const key of Object.keys(localStorage)) {
    if (LOCAL_PREFIXES.some((p) => key.startsWith(p))) localStorage.removeItem(key);
  }
  // The Chapter listened to last, which the offline Reading tab names.
  localStorage.removeItem('audiobook.last');
  // After the removals, which make room; a full storage must never keep a Listener's data.
  keepIfRoom(CLEARED_KEY, String((Number(localStorage.getItem(CLEARED_KEY)) || 0) + 1));
}

function keepIfRoom(key: string, value: string) {
  try {
    localStorage.setItem(key, value);
  } catch {
    // Without it the same clearing is only done again, or not heard of in another tab.
  }
}

/** Call with the signed-in Listener's id; another Listener on the same browser starts clean. */
export function rememberListener(sub: string) {
  if (localStorage.getItem(LISTENER_KEY) !== sub) {
    clearLocalProgress();
    keepIfRoom(LISTENER_KEY, sub);
  }
}

// Saves of one Book run one after the other, so a save never reads the revision while another is in flight.
const chains = new Map<string, Promise<unknown>>();
function serial<T>(bookId: string, job: () => Promise<T>): Promise<T> {
  const run = (chains.get(bookId) ?? Promise.resolve()).then(job, job);
  chains.set(bookId, run.catch(() => undefined));
  return run;
}

/** How long opening a Book waits for a save of it that is still under way. */
export const OPEN_WAIT_MS = 3000;

/** Resolves when the saves under way, of one Book or of all, have been answered or have failed; after `ms` at the latest. */
export async function savesSettled(ms: number, bookId?: string): Promise<void> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const saves = bookId === undefined ? [...chains.values()] : [chains.get(bookId)];
  await Promise.race([Promise.all(saves), new Promise((resolve) => (timer = setTimeout(resolve, ms)))]);
  clearTimeout(timer);
}

/** Forgets saves under way; for tests. */
export function resetSaves() {
  chains.clear();
}

/** Resolves true when the record was taken for what this device remembers. */
function meetServer(bookId: string, revision: number, places: Pending, take: boolean): Promise<boolean> {
  const since = cleared;
  return serial(bookId, async () => {
    if (since !== cleared) return false;
    const seen = readRevision(bookId);
    if (readPending(bookId)) {
      // A queued place goes over this record only if it was made on it; otherwise it is about to conflict,
      // and laying one over the other would mix two devices.
      if (revision === seen) rememberAnswer(bookId, revision, places);
      return false;
    }
    // An answer older than a save made here has nothing to tell.
    if (revision < seen) return false;
    if (take) writeRevision(bookId, revision);
    rememberAnswer(bookId, revision, places);
    return true;
  });
}

/**
 * Takes the server's revision on opening a Book, never lowering one this device just got from a save. A place
 * that is queued by then was made without having seen that revision, so it has to meet it as a conflict.
 */
export const seeServer = (bookId: string, revision: number, places: Pending = {}) => meetServer(bookId, revision, places, true);

/**
 * Remembers what a page that only shows the place was told. The revision stays: a session that is running here
 * must still meet another device's place as a conflict.
 */
export const rememberServer = (bookId: string, revision: number, places: Pending) => meetServer(bookId, revision, places, false);

/**
 * For a Chapter opened where the Listener already chose to be: a record newer than this device has seen was not
 * shown to them, so taking its revision would let the next save overwrite it unasked (ADR-0004). True when they
 * have to be asked. It takes its turn behind the saves under way, so this device's own save is not mistaken for
 * another's. A queued place meets the record when it is sent.
 */
export function unseenRecord(bookId: string, record: Progress, shown?: Pending): Promise<boolean> {
  const since = cleared;
  return serial(
    bookId,
    async () => since === cleared && !readPending(bookId) && record.revision > readRevision(bookId) && !nothingToChoose(bookId, record, shown)
  );
}

/** The Books with a place that waits to be sent. */
export const pendingBooks = () =>
  Object.keys(localStorage)
    .filter((key) => key.startsWith(pendingKey('')))
    .map((key) => key.slice(pendingKey('').length));

export type SaveOutcome =
  | { kind: 'saved'; progress: Progress }
  | { kind: 'conflict'; current: Progress }
  | { kind: 'queued' }
  /** The Listener's places were cleared meanwhile: nothing was sent on, and nothing kept. */
  | { kind: 'forgotten' };

/** A refusal that a later send of the same place may not meet again. */
const retryable = (err: unknown) =>
  err instanceof TypeError ||
  err instanceof SignInRequiredError ||
  (err instanceof ApiError && (err.status === 408 || err.status === 429 || err.status >= 500));

/**
 * Saves a place. When the network or the server fails for now, the latest place is kept on the device and sent
 * later. Keeping only the newest place is enough because every send carries the revision the device last saw.
 */
export function savePlace(bookId: string, patch: Pending, shown?: Pending): Promise<SaveOutcome> {
  const since = cleared;
  // At once: the save may wait behind one that hangs.
  rememberSaved(bookId, patch);
  return serial(bookId, () => sendPlace(bookId, patch, since, shown));
}

async function sendPlace(bookId: string, patch: Pending, since: number, shown?: Pending): Promise<SaveOutcome> {
  // Asked after every wait: a save of a Listener who has signed out must neither be sent nor leave anything behind.
  const forgotten = () => since !== cleared;
  if (forgotten()) return { kind: 'forgotten' };
  const merged: Pending = { ...readPending(bookId), ...patch };
  // Again: the answer to an earlier save may have replaced it meanwhile.
  rememberSaved(bookId, merged);
  const queue = () => localStorage.setItem(pendingKey(bookId), JSON.stringify(merged));
  const put = () => progressApi.put(bookId, { revision: readRevision(bookId), device: deviceLabel(), ...merged });
  try {
    let result = await put();
    if (forgotten()) return { kind: 'forgotten' };
    if (result.kind === 'conflict' && nothingToChoose(bookId, result.current, shown)) {
      writeRevision(bookId, result.current.revision);
      result = await put();
      if (forgotten()) return { kind: 'forgotten' };
    }
    if (result.kind === 'conflict') {
      // The other device's places are remembered only when the Listener takes them.
      queue();
      return result;
    }
    rememberAnswer(bookId, result.progress.revision, result.progress);
    writeRevision(bookId, result.progress.revision);
    localStorage.removeItem(pendingKey(bookId));
    return { kind: 'saved', progress: result.progress };
  } catch (err) {
    if (forgotten()) return { kind: 'forgotten' };
    if (retryable(err)) queue();
    if (err instanceof TypeError) return { kind: 'queued' };
    throw err;
  }
}

/**
 * Sends a place saved while offline, or null when by its turn nothing is left to send. A conflict leaves it
 * queued for the Listener to decide.
 */
export function flushPending(bookId: string, shown?: Pending): Promise<SaveOutcome | null> {
  const since = cleared;
  // Read in its turn: a save ahead of it may have sent the queue, or put newer places in it.
  return serial(bookId, async () => (readPending(bookId) ? sendPlace(bookId, {}, since, shown) : null));
}

/** Accepts the other device's place: its revision becomes ours and our queued place is dropped. */
export function adoptRevision(bookId: string, revision: number, places: Pending = {}) {
  writeRevision(bookId, revision);
  rememberAnswer(bookId, revision, places);
  localStorage.removeItem(pendingKey(bookId));
}

/** Keeps this device's place over the other one: the next save carries the fresh revision. */
export function keepLocal(bookId: string, revision: number) {
  writeRevision(bookId, revision);
}

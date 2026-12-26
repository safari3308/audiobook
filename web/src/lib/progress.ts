import type { ChapterRef, TimedSentence } from '../api/library';
import { progressApi, type Place, type Progress } from '../api/progress';
import { locate, partOffsets } from './playback';

const DEVICE_KEY = 'audiobook.device';
const revKey = (bookId: string) => `audiobook.rev.${bookId}`;
const pendingKey = (bookId: string) => `audiobook.pending.${bookId}`;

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

export function readPending(bookId: string): Pending | null {
  try {
    const v = JSON.parse(localStorage.getItem(pendingKey(bookId)) ?? 'null') as Pending | null;
    return v && (v.stopped || v.interaction) ? v : null;
  } catch {
    return null;
  }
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
const LOCAL_PREFIXES = ['audiobook.rev.', 'audiobook.pending.'];

/** Forgets queued places and revisions, which belong to one Listener. */
export function clearLocalProgress() {
  for (const key of Object.keys(localStorage)) {
    if (LOCAL_PREFIXES.some((p) => key.startsWith(p))) localStorage.removeItem(key);
  }
}

/** Call with the signed-in Listener's id; another Listener on the same browser starts clean. */
export function rememberListener(sub: string) {
  if (localStorage.getItem(LISTENER_KEY) !== sub) {
    clearLocalProgress();
    localStorage.setItem(LISTENER_KEY, sub);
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

/**
 * Takes the server's revision on opening a Book, never lowering one this device just got from a save. A place
 * that is queued by then was made without having seen that revision, so it has to meet it as a conflict.
 */
export function seeServer(bookId: string, revision: number): Promise<void> {
  return serial(bookId, async () => {
    if (!readPending(bookId) && revision > readRevision(bookId)) writeRevision(bookId, revision);
  });
}

export type SaveOutcome =
  | { kind: 'saved'; progress: Progress }
  | { kind: 'conflict'; current: Progress }
  | { kind: 'queued' };

/**
 * Saves a place. With a network failure the latest place is kept on the device and sent later. Keeping
 * only the newest place is enough because every send carries the revision the device last saw.
 */
export function savePlace(bookId: string, patch: Pending): Promise<SaveOutcome> {
  return serial(bookId, () => sendPlace(bookId, patch));
}

async function sendPlace(bookId: string, patch: Pending): Promise<SaveOutcome> {
  const merged: Pending = { ...readPending(bookId), ...patch };
  const put = () => progressApi.put(bookId, { revision: readRevision(bookId), device: deviceLabel(), ...merged });
  try {
    let result = await put();
    if (result.kind === 'conflict' && !result.current.stopped && !result.current.interaction) {
      // The server has no place to show (it was reset): there is nothing to choose between.
      writeRevision(bookId, result.current.revision);
      result = await put();
    }
    if (result.kind === 'conflict') {
      localStorage.setItem(pendingKey(bookId), JSON.stringify(merged));
      return result;
    }
    writeRevision(bookId, result.progress.revision);
    localStorage.removeItem(pendingKey(bookId));
    return { kind: 'saved', progress: result.progress };
  } catch (err) {
    if (err instanceof TypeError) {
      localStorage.setItem(pendingKey(bookId), JSON.stringify(merged));
      return { kind: 'queued' };
    }
    throw err;
  }
}

/** Sends a place saved while offline. A conflict leaves it queued for the Listener to decide. */
export async function flushPending(bookId: string): Promise<SaveOutcome | null> {
  const pending = readPending(bookId);
  return pending ? savePlace(bookId, pending) : null;
}

/** Accepts the other device's place: its revision becomes ours and our queued place is dropped. */
export function adoptRevision(bookId: string, revision: number) {
  writeRevision(bookId, revision);
  localStorage.removeItem(pendingKey(bookId));
}

/** Keeps this device's place over the other one: the next save carries the fresh revision. */
export function keepLocal(bookId: string, revision: number) {
  writeRevision(bookId, revision);
}

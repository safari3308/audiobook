import type { Mark } from '../lib/marks';
import { ApiError } from './books';

export interface LibraryItem {
  id: string;
  title: string;
  author: string;
  language: 'vi' | 'en';
  cover?: string;
  series?: string;
  seriesIndex?: number;
  durationSeconds: number;
  publishedAt: string;
  chapterCount: number;
}

export interface PartRef {
  index: number;
  audio: string;
  timing: string;
  durationSeconds: number;
  size: number;
  firstSentence: string;
  lastSentence: string;
}

export interface ChapterRef {
  id: string;
  title: string;
  durationSeconds: number;
  /** Empty for a Chapter without audio. */
  parts: PartRef[];
  /** Why there is none: the audio comes with a later publish, or the Chapter is text only (ADR-0013). */
  noAudio?: 'later' | 'never';
}

export interface PublishedManifest {
  id: string;
  title: string;
  author: string;
  language: 'vi' | 'en';
  voice: string;
  cover?: string;
  series?: string;
  seriesIndex?: number;
  publishedAt: string;
  durationSeconds: number;
  chapters: ChapterRef[];
  /** Absent for Books published before spec 025, or without any. */
  contributors?: { name: string; role: string }[];
  credits?: string;
}

export interface TimedSentence {
  id: string;
  start: number;
  end: number;
}

export interface PartTiming {
  part: number;
  durationSeconds: number;
  sentences: TimedSentence[];
}

export interface ChapterText {
  id: string;
  paragraphs: { kind: string; sentences: { id: string; text: string; marks?: Mark[] }[] }[];
}

/** The server has no sign-in yet (or the session ended). */
export class SignInRequiredError extends ApiError {
  constructor(message: string) {
    super(401, message);
    this.name = 'SignInRequiredError';
  }
}

async function failure(res: Response): Promise<never> {
  let message = `Request failed with status ${res.status}`;
  let code: string | undefined;
  try {
    const body = (await res.json()) as { error?: string; code?: string };
    if (body.error) message = body.error;
    code = body.code;
  } catch {
    // keep the generic message
  }
  if (res.status === 401) throw new SignInRequiredError(message);
  const err = new ApiError(res.status, message);
  err.code = code;
  throw err;
}

const base = '/api/library';

/** URL of one published file; also the key it is stored under for offline use. */
export const fileUrl = (bookId: string, path: string) =>
  `${base}/books/${encodeURIComponent(bookId)}/files/${path.split('/').map(encodeURIComponent).join('/')}`;

export const manifestUrl = (bookId: string) => `${base}/books/${encodeURIComponent(bookId)}`;

export const libraryApi = {
  list: async (): Promise<LibraryItem[]> => {
    const res = await fetch(base);
    if (!res.ok) return failure(res);
    return (await res.json()) as LibraryItem[];
  },
  /** Network first, so republished Books show up; the offline copy answers when the network is down. */
  manifest: async (bookId: string): Promise<PublishedManifest> => {
    let res: Response;
    try {
      res = await fetch(manifestUrl(bookId));
    } catch (err) {
      const hit = await cachedOnly(manifestUrl(bookId));
      if (!hit) throw err;
      res = hit;
    }
    if (!res.ok) return failure(res);
    return (await res.json()) as PublishedManifest;
  },
  /** Reads a JSON file of a Book, from the offline copy when there is one, unless that one is out of date. */
  json: async <T>(bookId: string, path: string, { networkFirst = false } = {}): Promise<T> => {
    const url = fileUrl(bookId, path);
    const res = await (networkFirst ? fetchOrCached(url) : cachedOrFetch(url));
    if (!res.ok) return failure(res);
    return (await res.json()) as T;
  },
};

/** Cache name for downloaded Chapters. */
export const OFFLINE_CACHE = 'audiobook-offline-v1';

async function cachedOnly(url: string): Promise<Response | undefined> {
  if (typeof caches === 'undefined') return undefined;
  try {
    return await (await caches.open(OFFLINE_CACHE)).match(url);
  } catch {
    return undefined;
  }
}

/** Answers from the network; the offline copy answers when the network or the server cannot. */
async function fetchOrCached(url: string): Promise<Response> {
  try {
    const res = await fetch(url);
    return res.ok ? res : ((await cachedOnly(url)) ?? res);
  } catch (err) {
    const hit = await cachedOnly(url);
    if (!hit) throw err;
    return hit;
  }
}

/** Answers from the offline cache when the file was downloaded, otherwise from the network. */
export async function cachedOrFetch(url: string): Promise<Response> {
  if (typeof caches !== 'undefined') {
    try {
      const hit = await (await caches.open(OFFLINE_CACHE)).match(url);
      if (hit) return hit;
    } catch {
      // cache storage unavailable: use the network
    }
  }
  return fetch(url);
}

import { ApiError } from './books';
import type { LocatedPlace } from '../lib/place';
import { SignInRequiredError } from './library';

export interface Place {
  chapterId: string;
  /** The Part's `index` (1-based). */
  part: number;
  /** Seconds from the start of that Part. */
  offset: number;
  sentenceId?: string;
  sentenceIndex: number;
}

export interface Progress {
  bookId: string;
  revision: number;
  device: string;
  stopped?: Place;
  interaction?: Place;
  updatedAt: string;
}

/** A record of the list, with where its places are in the published Book (spec 034). */
export interface ListedProgress extends Progress {
  /** Absent when the Book is not published; a place whose Chapter is gone is left out. */
  book?: {
    durationSeconds: number;
    chapterCount: number;
    lastAudioChapterNumber: number;
    audioLater: boolean;
    audioEndsForNow: boolean;
    stopped?: LocatedPlace;
    interaction?: LocatedPlace;
  };
}

export interface SaveBody {
  revision: number;
  device: string;
  stopped?: Place;
  interaction?: Place;
}

export type PutResult = { kind: 'ok'; progress: Progress } | { kind: 'conflict'; current: Progress };

async function fail(res: Response): Promise<never> {
  let message = `Request failed with status ${res.status}`;
  try {
    const body = (await res.json()) as { error?: string };
    if (body.error) message = body.error;
  } catch {
    // keep the generic message
  }
  if (res.status === 401) throw new SignInRequiredError(message);
  throw new ApiError(res.status, message);
}

export const progressApi = {
  list: async (): Promise<ListedProgress[]> => {
    const res = await fetch('/api/progress');
    if (!res.ok) return fail(res);
    return (await res.json()) as ListedProgress[];
  },
  /** The Listener's Progress for a Book, or null when there is none yet. */
  get: async (bookId: string): Promise<Progress | null> => {
    const res = await fetch(`/api/progress/${encodeURIComponent(bookId)}`);
    if (res.status === 404) return null;
    if (!res.ok) return fail(res);
    return (await res.json()) as Progress;
  },
  put: async (bookId: string, body: SaveBody): Promise<PutResult> => {
    const res = await fetch(`/api/progress/${encodeURIComponent(bookId)}`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (res.status === 409) {
      const body = (await res.json()) as { current: Progress };
      return { kind: 'conflict', current: body.current };
    }
    if (!res.ok) return fail(res);
    return { kind: 'ok', progress: (await res.json()) as Progress };
  },
};

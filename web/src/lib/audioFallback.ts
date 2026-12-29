import { AUDIO_TYPE } from './offline';

/** Where the audio on the element came from: Storage itself, the offline copy, or a fetch after Storage's failed. */
export type AudioFrom = 'network' | 'download' | 'fallback';

/** Why audio could not be played, for the line under the error message. It never holds a URL. */
export interface PlaybackFailure {
  from: AudioFrom;
  /** MediaError code of the element. */
  code?: number;
  /** Name of the rejection or exception. */
  name?: string;
  message?: string;
  /** HTTP status of a fetch that was answered with an error. */
  status?: number;
  /** For a second try: the media error that led to it. */
  firstCode?: number;
  /** The Storage that holds the audio cannot be reached: the Book can still be read (spec 037, FR-12). */
  unreachable?: boolean;
}

export class AudioFetchError extends Error {
  constructor(
    readonly status: number,
    /** Hosting's name for the refusal, when it gave one. */
    readonly code?: string
  ) {
    super('');
    this.name = 'AudioFetchError';
  }
}

// The errors of a fetch that got no HTTP answer at all, as opposed to one whose body broke off.
const unanswered = new WeakSet<object>();

/**
 * Whether a failed fetch of audio says that its Storage cannot be reached: it got no answer, or Hosting answered
 * that the Storage is unavailable. A device that is offline says nothing about the Storage.
 */
export function audioUnreachable(err: unknown): boolean {
  if (navigator.onLine === false) return false;
  if (err instanceof AudioFetchError) return err.status === 503 && err.code === 'storage_unavailable';
  return typeof err === 'object' && err !== null && unanswered.has(err);
}

// Set once a missing type was why the URL itself did not play and a fetched Blob did, so later Parts do not
// fail first. A passing network or sign-in error never sets it.
let needed = false;

export const needsFetchedAudio = () => needed;
export const rememberFetchedAudio = () => {
  needed = true;
};
/** Forgets it; for tests. */
export const resetFetchedAudio = () => {
  needed = false;
};

/**
 * Fetches one Part whole and hands it out as a blob URL of the right type. `untyped` says that Storage answered
 * with no audio type.
 */
export async function fetchedAudio(url: string, signal: AbortSignal): Promise<{ src: string; revoke: () => void; from: AudioFrom; untyped: boolean }> {
  // The element asked for the same URL without CORS; a cached answer to that may not be readable here.
  let res: Response;
  try {
    res = await fetch(url, { signal, cache: 'no-store' });
  } catch (err) {
    if (!signal.aborted && typeof err === 'object' && err !== null) unanswered.add(err);
    throw err;
  }
  if (!res.ok) {
    const body = (await res.json().catch(() => null)) as { code?: string } | null;
    throw new AudioFetchError(res.status, body?.code);
  }
  const blob = await res.blob();
  signal.throwIfAborted();
  const src = URL.createObjectURL(blob.slice(0, blob.size, AUDIO_TYPE));
  return { src, revoke: () => URL.revokeObjectURL(src), from: 'fallback', untyped: !blob.type.startsWith('audio/') };
}

/** A browser's own words, made safe to show: no URL (a presigned one carries a signature), and short. */
export function technicalText(text: string | undefined): string {
  return (text ?? '')
    .replace(/\b(?:blob:|https?:\/\/)\S+|\S*[/?]\S*=\S*/gi, '…')
    .trim()
    .slice(0, 120);
}

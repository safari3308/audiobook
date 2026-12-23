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
}

export class AudioFetchError extends Error {
  constructor(readonly status: number) {
    super('');
    this.name = 'AudioFetchError';
  }
}

// Set once a fetched Blob played where the URL itself did not, so later Parts do not fail first.
let needed = false;

export const needsFetchedAudio = () => needed;
export const rememberFetchedAudio = () => {
  needed = true;
};
/** Forgets it; for tests. */
export const resetFetchedAudio = () => {
  needed = false;
};

/** Fetches one Part whole and hands it out as a blob URL of the right type. */
export async function fetchedAudio(url: string, signal: AbortSignal): Promise<{ src: string; revoke: () => void; from: AudioFrom }> {
  // The element asked for the same URL without CORS; a cached answer to that may not be readable here.
  const res = await fetch(url, { signal, cache: 'no-store' });
  if (!res.ok) throw new AudioFetchError(res.status);
  const blob = await res.blob();
  signal.throwIfAborted();
  const src = URL.createObjectURL(blob.slice(0, blob.size, AUDIO_TYPE));
  return { src, revoke: () => URL.revokeObjectURL(src), from: 'fallback' };
}

/** A browser's own words, made safe to show: no URL (a presigned one carries a signature), and short. */
export function technicalText(text: string | undefined): string {
  return (text ?? '')
    .replace(/\b(?:blob:|https?:\/\/)\S+|\S*[/?]\S*=\S*/gi, '…')
    .trim()
    .slice(0, 120);
}

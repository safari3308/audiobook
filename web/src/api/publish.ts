import { ApiError } from './books';

export interface PublishConfig {
  configured: boolean;
  target: string;
}

export interface PublishJob {
  /** Tells the jobs apart; the answer of a start names the one it began. */
  id: number;
  bookId: string;
  state: 'running' | 'done' | 'failed' | 'conflict' | 'cancelled';
  filesDone: number;
  filesTotal: number;
  bytesDone: number;
  bytesTotal: number;
  error?: string;
  /** Names a failure the UI explains itself, such as an older Hosting that refused the manifest. */
  code?: 'hosting-outdated' | 'connection-refused' | 'changed' | 'storage-full' | 'storage-unavailable' | 'storage-gone';
  existing?: { id: string; title: string; publishedAt: string };
  /** In state conflict: the published Book was not published last by this Studio. */
  replace?: boolean;
  /** In state conflict: Chapters whose audio only Hosting knows about. */
  lose?: LoseList;
}

/** Why a Chapter goes out without audio: its text changed, it has none, or it is being narrated. */
export type LostReason = 'text' | 'none' | 'narrating';

/** Chapters whose audio Listeners would lose; the author confirms them by the key. */
export interface LoseList {
  count: number;
  /** The first of them, in Book order; capped, so use `count` for the number. */
  chapters: { id: string; title: string; reason: LostReason }[];
  key: string;
}

/** A place Hosting can keep audio in. */
export interface StorageState {
  name: string;
  label: string;
  main: boolean;
  /** Null when Hosting does not know it yet, which is not the same as nothing. */
  usedBytes: number | null;
  /** 0 is no limit. */
  limitBytes: number;
  /** A publish can use it now. */
  reachable: boolean;
}

/** Where the audio of one Book can go. */
export interface PublishPlaces {
  /** Empty when there is nothing to choose or to show: an older Hosting, or one Storage. */
  storages: StorageState[];
  /** Hosting holds the Book, which keeps `audioStorage`. */
  published: boolean;
  audioStorage?: string;
  /** What the audio of a publish takes, and what the other files take in the Main Storage. */
  audioBytes: number;
  otherBytes: number;
}

/** What an unpublish gives back in one Storage. */
export interface Freed {
  storage: string;
  bytes: number;
}

/** What the author decided for one publish. */
export interface PublishOptions {
  overwrite: boolean;
  /** The chosen Audio Storage, when there was a choice. */
  audioStorage?: string;
  /** The key of the confirmed list of the readiness. */
  asText?: string;
  /** The key of the confirmed list of a job in state conflict. */
  hostedAsText?: string;
}

export interface PublishStatus {
  state: 'none' | 'published' | 'changed';
  publishedAt?: string;
  target: string;
  job: PublishJob | null;
}

export interface PublishReadiness {
  /** Chapters set to Narrate, and how many of them go out with audio; the others go out as text for now. */
  included: number;
  ready: number;
  /** Chapters published without audio for good. */
  textOnly: number;
  /** Chapters set to Narrate without the Introduction, and those of them with audio; a publish needs one. */
  narratedText: number;
  readyText: number;
  /** Chapters whose audio was made with another voice or speed than the Book has now. */
  earlierVoice: number;
  lose: LoseList;
  /** Files this publish needs on Hosting, and the least the Book needs once every Chapter has audio. */
  files: number;
  filesWithAllAudio: number;
  maxFiles: number;
  /** The Hosting limit this publish exceeds, or empty; `overLimitLater` is that of the Book with all audio. */
  overLimit: '' | 'files' | 'size';
  overLimitLater: '' | 'files' | 'size';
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
  const error = new ApiError(res.status, message);
  error.code = code;
  throw error;
}

async function json<T>(res: Response): Promise<T> {
  if (!res.ok) return failure(res);
  return (await res.json()) as T;
}

const bookUrl = (id: string) => `/api/studio/books/${encodeURIComponent(id)}/publish`;

export const publishApi = {
  config: async () => json<PublishConfig>(await fetch('/api/studio/publish')),
  status: async (id: string) => json<PublishStatus>(await fetch(bookUrl(id))),
  /** The job alone; cheap for the server, unlike the status of a published Book. */
  job: async (id: string) => json<{ job: PublishJob | null }>(await fetch(`${bookUrl(id)}/job`)),
  readiness: async (id: string) => json<PublishReadiness>(await fetch(`${bookUrl(id)}/readiness`)),
  storages: async (id: string) => json<PublishPlaces>(await fetch(`${bookUrl(id)}/storages`)),
  frees: async (id: string) => json<{ frees: Freed[] }>(await fetch(`${bookUrl(id)}/frees`)),
  start: async (id: string, options: PublishOptions) =>
    json<{ job: number }>(
      await fetch(bookUrl(id), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(options),
      })
    ),
  cancel: async (id: string) => {
    const res = await fetch(`${bookUrl(id)}/job`, { method: 'DELETE' });
    if (!res.ok) await failure(res);
  },
  unpublish: async (id: string) => {
    const res = await fetch(bookUrl(id), { method: 'DELETE' });
    if (!res.ok) await failure(res);
  },
};

/** Formats a byte count as KB / MB / GB. */
export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const units = ['KB', 'MB', 'GB'];
  let value = bytes / 1024;
  let i = 0;
  while (value >= 1024 && i < units.length - 1) {
    value /= 1024;
    i++;
  }
  return `${value.toFixed(value >= 10 ? 0 : 1)} ${units[i]}`;
}

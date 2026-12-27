import { ApiError } from './books';

export interface PublishConfig {
  configured: boolean;
  target: string;
}

export interface PublishJob {
  bookId: string;
  state: 'running' | 'done' | 'failed' | 'conflict' | 'cancelled';
  filesDone: number;
  filesTotal: number;
  bytesDone: number;
  bytesTotal: number;
  error?: string;
  /** Names a failure the UI explains itself: an older Hosting refused the manifest. */
  code?: 'hosting-outdated' | 'connection-refused';
  existing?: { id: string; title: string; publishedAt: string };
}

export interface PublishStatus {
  state: 'none' | 'published' | 'changed';
  publishedAt?: string;
  target: string;
  job: PublishJob | null;
}

export interface NotReadyChapter {
  id: string;
  title: string;
  state: string;
}

export interface PublishReadiness {
  /** Chapters set to Narrate, and how many of them have up-to-date audio. */
  included: number;
  ready: number;
  /** Chapters published without audio. */
  textOnly: number;
  /** Chapters set to Narrate without the Introduction; a Book needs one. */
  narratedText: number;
  /** The first Chapters Publish would refuse, in Book order; capped, so use included - ready for the count. */
  notReady: NotReadyChapter[];
  /** Files the Book needs on Hosting; a lower bound while Chapters are not ready. */
  files: number;
  maxFiles: number;
  /** The Hosting limit the Book already exceeds, or empty. */
  overLimit: '' | 'files' | 'size';
}

async function failure(res: Response): Promise<never> {
  let message = `Request failed with status ${res.status}`;
  try {
    const body = (await res.json()) as { error?: string };
    if (body.error) message = body.error;
  } catch {
    // keep the generic message
  }
  throw new ApiError(res.status, message);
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
  start: async (id: string, overwrite: boolean) =>
    json<unknown>(
      await fetch(bookUrl(id), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ overwrite }),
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

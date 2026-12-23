import { ApiError } from './books';
import type { NarrationJob } from './narration';

export type Level = 'info' | 'warning' | 'error';

export const sources = ['import', 'narration', 'tts', 'text', 'audio', 'publish', 'export', 'studio'] as const;
export type Source = (typeof sources)[number];

/** One Console entry pushed over the Studio event stream. The server sends values, the app makes the sentence. */
export interface ConsoleEntry {
  seq: number;
  at: string;
  level: Level;
  source: Source;
  kind: string;
  /** Which limit the entry counts against; see lib/activity. */
  quota?: 'passage' | 'chapter';
  bookId?: string;
  chapterId?: string;
  chapterTitle?: string;
  chunk?: number;
  chunks?: number;
  text?: string;
  cached?: boolean;
  upcoming?: string[];
  state?: string;
  name?: string;
  count?: number;
  total?: number;
  skipped?: number;
  bytes?: number;
  attempt?: number;
  error?: string;
  details?: string;
  /** The job snapshot after a narration entry; only the newest entry that had one keeps it. */
  job?: NarrationJob;
}

export const consoleApi = {
  /** Empties the Console in every open tab. A running job goes on. */
  clear: async () => {
    const res = await fetch('/api/studio/console', { method: 'DELETE' });
    if (!res.ok) throw new ApiError(res.status, res.statusText);
  },
};

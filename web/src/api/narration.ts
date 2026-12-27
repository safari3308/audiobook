import { ApiError } from './books';

export interface TtsVoice {
  id: string;
  name: string;
  gender: string;
  description: string;
  languages: string[];
  /** The rest is optional: older TTS services do not send it. */
  displayName?: string;
  /** Accent per language: north, central or south for vi; us, uk, au or other for en. */
  region?: Record<string, string>;
  /** Per language: syllables per second for vi, words per second for en. */
  speakingRate?: Record<string, number>;
  /** "service" and "bundle" are the author's own voices, anything else came with the service. */
  source?: string;
  /** The service's default voice for the language asked for. */
  default?: boolean;
}

export interface TtsStatus {
  reachable: boolean;
  ffmpeg: boolean;
  voices: TtsVoice[];
  error?: string;
  /** The API the TTS service speaks. With "openai" the voices are the added ones, of every language. */
  api?: 'audiobook' | 'openai';
  /** The service answers but does not take the token. */
  refused?: boolean;
  /** Why the added voices could not be read from the settings file; apart from the state of the service. */
  voicesError?: string;
}

/** A voice the author describes, for a service that lists none. */
export interface AddedVoice {
  code: string;
  languages: string[];
  name?: string;
  gender?: 'female' | 'male' | '';
}

export interface NarrationJob {
  /** Tells one job of this run of Studio from another. */
  id?: string;
  bookId: string;
  state: 'running' | 'done' | 'failed' | 'cancelled';
  chapterId?: string;
  chunksDone: number;
  chunksTotal: number;
  failures?: { chapterId: string; error: string }[];
  /** Chapters the job narrates, and those finished so far (resume = plan minus finished). */
  plan?: string[];
  finished?: string[];
  /** The voice or speed was saved after this job paused: its plan no longer applies. */
  voiceChanged?: boolean;
  chapterNumber?: number;
  chapterChunksDone?: number;
  chapterChunksTotal?: number;
}

/** A Chapter's narrated audio as the Studio Preview plays it; Sentence times count from the Chapter start. */
export interface ChapterPreview {
  state: 'none' | 'ready' | 'stale';
  /** The audio was made from another text, so it is not published. */
  textChanged?: boolean;
  durationSeconds: number;
  /** Changes on every narration; absent without audio. */
  audioVersion?: string;
  parts: { index: number; durationSeconds: number }[];
  sentences: { id: string; start: number; end: number }[];
}

/** The chapters a paused job still has to narrate. */
export function remainingChapters(job: NarrationJob | null): string[] {
  if (!job || job.state !== 'cancelled' || job.voiceChanged) return [];
  const finished = new Set(job.finished ?? []);
  return (job.plan ?? []).filter((id) => !finished.has(id));
}

export interface ChapterNarration {
  id: string;
  state: 'none' | 'ready' | 'stale' | 'running' | 'failed';
  parts: number;
  durationSeconds: number;
  /** Changes on every narration; absent without audio. */
  audioVersion?: string;
  error?: string;
}

/** What one Chapter holds on disk; only Chapters with audio or cache files are listed. */
export interface ChapterStorage {
  hasAudio: boolean;
  audioBytes: number;
  cacheBytes: number;
}

/** Disk use of a Book's narration (Parts, timings, chunk cache). */
export interface NarrationStorage {
  audioChapters: number;
  audioBytes: number;
  cacheBytes: number;
  chapters: Record<string, ChapterStorage>;
}

/** What a clear request removed. */
export interface Cleared {
  chapters: number;
  bytes: number;
}

export interface NarrationInfo {
  job: NarrationJob | null;
  chapters: ChapterNarration[];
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

const bookUrl = (id: string) => `/api/studio/books/${encodeURIComponent(id)}`;

const VOICES = '/api/studio/tts/voices';
const sendVoice = (method: string, voice: AddedVoice) => ({ method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(voice) });

export const narrationApi = {
  ttsStatus: async (lang: string) => json<TtsStatus>(await fetch(`/api/studio/tts?lang=${encodeURIComponent(lang)}`)),

  /** Returns the preview audio as a Blob. */
  preview: async (voice: string, language: string, speed: number): Promise<Blob> => {
    const res = await fetch('/api/studio/tts/preview', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ voice, language, speed }),
    });
    if (!res.ok) return failure(res);
    return res.blob();
  },

  addVoice: async (voice: AddedVoice) => json<unknown>(await fetch(VOICES, sendVoice('POST', voice))),

  updateVoice: async (voice: AddedVoice) => json<unknown>(await fetch(VOICES, sendVoice('PUT', voice))),

  /** How many Books use the voice. */
  voiceUsage: async (code: string) => json<{ books: number }>(await fetch(`${VOICES}/usage?code=${encodeURIComponent(code)}`)),

  /** Removes the description only; Books keep their audio and the code. */
  removeVoice: async (code: string) => json<unknown>(await fetch(`${VOICES}?code=${encodeURIComponent(code)}`, { method: 'DELETE' })),

  /** `voiceName` is the name shown for the voice; the Introduction says it. */
  setVoice: async (id: string, voice: string, speed: number, voiceName = '') =>
    json<unknown>(
      await fetch(`${bookUrl(id)}/voice`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ voice, speed, voiceName }),
      })
    ),

  chapterPreview: async (id: string, cid: string) =>
    json<ChapterPreview>(await fetch(`${bookUrl(id)}/chapters/${encodeURIComponent(cid)}/preview`)),

  get: async (id: string) => json<NarrationInfo>(await fetch(`${bookUrl(id)}/narration`)),

  /** With replace, the named chapters are narrated again from scratch instead of reusing cached passages. */
  start: async (id: string, chapters: string[] = [], replace = false) =>
    json<unknown>(
      await fetch(`${bookUrl(id)}/narration`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(replace ? { chapters, replace } : { chapters }),
      })
    ),

  cancel: async (id: string) => {
    const res = await fetch(`${bookUrl(id)}/narration`, { method: 'DELETE' });
    if (!res.ok) await failure(res);
  },

  storage: async (id: string) => json<NarrationStorage>(await fetch(`${bookUrl(id)}/narration/storage`)),

  /** Deletes every Chapter's audio and the whole chunk cache. Answers 409 while a job runs. */
  clearAudio: async (id: string) => json<Cleared>(await fetch(`${bookUrl(id)}/narration/audio`, { method: 'DELETE' })),

  /** Deletes the whole chunk cache and keeps narrated audio. */
  clearCache: async (id: string) => json<Cleared>(await fetch(`${bookUrl(id)}/narration/cache`, { method: 'DELETE' })),

  /** Deletes one Chapter's audio and its chunk cache. */
  clearChapterAudio: async (id: string, cid: string) =>
    json<Cleared>(await fetch(`${bookUrl(id)}/chapters/${encodeURIComponent(cid)}/narration/audio`, { method: 'DELETE' })),

  /** The version keeps the browser from playing the audio of an earlier narration, which had the same path. */
  audioUrl: (id: string, cid: string, part: number, version?: string) =>
    `${bookUrl(id)}/chapters/${encodeURIComponent(cid)}/audio/${part}${version ? `?v=${encodeURIComponent(version)}` : ''}`,
};

/** Formats seconds as m:ss or h:mm:ss. */
export function formatDuration(totalSeconds: number): string {
  const s = Math.max(0, Math.round(totalSeconds));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = String(s % 60).padStart(2, '0');
  return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${sec}` : `${m}:${sec}`;
}

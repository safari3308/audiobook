import type { ChapterNarration } from '../api/narration';

/** True when the Chapter has audio on disk, up to date or not; narrating it then replaces that audio. */
export const hasAudio = (status: ChapterNarration | undefined): boolean => (status?.parts ?? 0) > 0;

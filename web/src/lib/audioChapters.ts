/**
 * Which Chapters of a published Book have audio (spec 033). Everything that goes from one Chapter to another
 * to play it asks here.
 */
import type { ChapterRef } from '../api/library';

export const hasAudio = (chapter: Pick<ChapterRef, 'parts'>) => chapter.parts.length > 0;

export const firstAudio = (chapters: ChapterRef[]) => chapters.find(hasAudio);

/** The nearest Chapter with audio after this one, past both kinds without. */
export function nextAudio(chapters: ChapterRef[], chapterId: string): ChapterRef | undefined {
  const at = chapters.findIndex((c) => c.id === chapterId);
  return at < 0 ? undefined : chapters.slice(at + 1).find(hasAudio);
}

export function previousAudio(chapters: ChapterRef[], chapterId: string): ChapterRef | undefined {
  const at = chapters.findIndex((c) => c.id === chapterId);
  return chapters.slice(0, Math.max(0, at)).reverse().find(hasAudio);
}

/**
 * What follows when a Chapter has played to its end: the next one with audio, passing over Text only ones;
 * a stop because audio comes later; or the end.
 */
export type AfterChapter = { kind: 'play'; chapter: ChapterRef } | { kind: 'later' } | { kind: 'end' };

export function afterChapter(chapters: ChapterRef[], chapterId: string): AfterChapter {
  const at = chapters.findIndex((c) => c.id === chapterId);
  if (at < 0) return { kind: 'end' };
  for (const chapter of chapters.slice(at + 1)) {
    if (hasAudio(chapter)) return { kind: 'play', chapter };
    if (chapter.noAudio === 'later') return { kind: 'later' };
  }
  return { kind: 'end' };
}

export interface AudioSummary {
  /** 1-based; 0 when no Chapter has audio. */
  lastAudioChapterNumber: number;
  /** Audio of some Chapter comes later. */
  audioLater: boolean;
  /** Such a Chapter follows the last one with audio. The Go side has the same rule (library.AudioSummary). */
  endsForNow: boolean;
  withAudio: number;
  /** Chapters that have audio or will get it; Text only ones never do. */
  planned: number;
}

export function audioSummary(chapters: ChapterRef[]): AudioSummary {
  const summary = { lastAudioChapterNumber: 0, audioLater: false, endsForNow: false, withAudio: 0, planned: 0 };
  chapters.forEach((c, i) => {
    if (hasAudio(c)) {
      summary.lastAudioChapterNumber = i + 1;
      summary.withAudio++;
      summary.endsForNow = false;
    }
    if (c.noAudio === 'later') summary.audioLater = summary.endsForNow = true;
    if (hasAudio(c) || c.noAudio === 'later') summary.planned++;
  });
  return summary;
}

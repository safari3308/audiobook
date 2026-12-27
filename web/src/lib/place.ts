import type { PublishedManifest } from '../api/library';
import type { Place } from '../api/progress';
import { partOffsets } from './playback';

/** Up to this much audio apart, the two places of a record mean the same stop (spec 034, A1). */
export const ASK_APART_SECONDS = 10 * 60;

/** Where a Place is in a published Book; the same fields Hosting adds to the Progress list. */
export interface LocatedPlace {
  chapterTitle: string;
  chapterNumber: number;
  chapterSeconds: number;
  bookSeconds: number;
  chapterDurationSeconds: number;
}

export interface Places {
  stopped?: Place;
  interaction?: Place;
}

/** Within this much of the end of the last Chapter the Book is over (spec 034, B1). */
export const END_SECONDS = 5;

/** Where a time of a Chapter is; null when the Book no longer has the Chapter. */
export function locateTime(manifest: PublishedManifest, chapterId: string, chapterSeconds: number): LocatedPlace | null {
  let before = 0;
  for (const [i, chapter] of manifest.chapters.entries()) {
    if (chapter.id === chapterId) {
      return {
        chapterTitle: chapter.title,
        chapterNumber: i + 1,
        chapterSeconds,
        bookSeconds: before + chapterSeconds,
        chapterDurationSeconds: chapter.durationSeconds,
      };
    }
    before += chapter.durationSeconds;
  }
  return null;
}

/** Where a Place is, by Part and offset, clamped to the Part; null when the Book no longer has its Chapter. */
export function locatePlace(manifest: PublishedManifest, place: Place): LocatedPlace | null {
  const chapter = manifest.chapters.find((c) => c.id === place.chapterId);
  if (!chapter) return null;
  const at = Math.max(0, chapter.parts.findIndex((p) => p.index === place.part));
  const offset = Math.min(Math.max(0, place.offset), chapter.parts[at]?.durationSeconds ?? 0);
  return locateTime(manifest, chapter.id, (partOffsets(chapter.parts)[at] ?? 0) + offset);
}

export interface Counting {
  /** Which of the two places counts. */
  from: keyof Places;
  at: LocatedPlace;
  /** The two places are so far apart that the Listener has to say which one is meant. */
  ask: boolean;
}

// Offsets are stored in tenths; without rounding, sums of them can miss a limit by a hair.
const tenths = (seconds: number) => Math.round(seconds * 10) / 10;

/** The table in spec 034, A1, on places already found in the Book; null when neither is. */
export function counting(stopped: LocatedPlace | null | undefined, interaction: LocatedPlace | null | undefined): Counting | null {
  if (stopped && interaction) {
    const apart = tenths(Math.abs(stopped.bookSeconds - interaction.bookSeconds));
    return apart <= ASK_APART_SECONDS ? { from: 'stopped', at: stopped, ask: false } : { from: 'interaction', at: interaction, ask: true };
  }
  if (stopped) return { from: 'stopped', at: stopped, ask: false };
  return interaction ? { from: 'interaction', at: interaction, ask: false } : null;
}

export interface CountingPlace extends Counting {
  place: Place;
}

/** The place to show and play; null when neither place is in the Book. */
export function countingPlace(manifest: PublishedManifest, places: Places): CountingPlace | null {
  const found = (place: Place | undefined) => (place ? locatePlace(manifest, place) : null);
  const counts = counting(found(places.stopped), found(places.interaction));
  const place = counts && places[counts.from];
  return counts && place ? { ...counts, place } : null;
}

export type ListenAction = 'start' | 'continue' | 'again';

/**
 * What the button of a Book does (spec 034, B1), from the place that counts. The Book is over at the end of the
 * last Chapter with audio; null, no button, when no Chapter has audio (spec 033).
 */
export function listenAction(counts: Pick<Counting, 'at' | 'ask'> | null, lastAudioChapterNumber: number): ListenAction | null {
  if (lastAudioChapterNumber === 0) return null;
  if (!counts) return 'start';
  const { at, ask } = counts;
  const over = at.chapterNumber === lastAudioChapterNumber && tenths(at.chapterDurationSeconds - at.chapterSeconds) <= END_SECONDS;
  return over && !ask ? 'again' : 'continue';
}

/** This close to the end of a Chapter, going on means the next one: playing would start the Chapter again. */
export const ENDED_SECONDS = 1;

/** The place is at the end of its Chapter. */
export const atChapterEnd = (at: LocatedPlace) => at.chapterDurationSeconds > 0 && at.chapterDurationSeconds - at.chapterSeconds < ENDED_SECONDS;

/** The Chapter of the place has no audio any more, so it is read. */
export const lostAudio = (at: LocatedPlace) => at.chapterDurationSeconds === 0;

/** The share of the Book before a place, in whole percent, rounded down. */
export function bookShare(bookSeconds: number, durationSeconds: number): number {
  if (!(durationSeconds > 0)) return 0;
  // Sums of tenths can end a hair below a whole percent.
  return Math.min(100, Math.max(0, Math.floor((bookSeconds * 100) / durationSeconds + 1e-6)));
}

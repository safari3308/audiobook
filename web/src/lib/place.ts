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

/** Where a Place is, by Part and offset, clamped to the Part; null when the Book no longer has its Chapter. */
export function locatePlace(manifest: PublishedManifest, place: Place): LocatedPlace | null {
  let before = 0;
  for (const [i, chapter] of manifest.chapters.entries()) {
    if (chapter.id === place.chapterId) {
      const at = Math.max(0, chapter.parts.findIndex((p) => p.index === place.part));
      const offset = Math.min(Math.max(0, place.offset), chapter.parts[at]?.durationSeconds ?? 0);
      const chapterSeconds = (partOffsets(chapter.parts)[at] ?? 0) + offset;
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

export interface CountingPlace {
  place: Place;
  at: LocatedPlace;
  /** The two places are so far apart that the Listener has to say which one is meant. */
  ask: boolean;
}

/** The place to show and play, by the table in spec 034, A1; null when neither place is in the Book. */
export function countingPlace(manifest: PublishedManifest, { stopped, interaction }: Places): CountingPlace | null {
  const found = (place: Place | undefined) => {
    const at = place ? locatePlace(manifest, place) : null;
    return place && at ? { place, at } : null;
  };
  const s = found(stopped);
  const i = found(interaction);
  if (s && i) {
    // Offsets are stored in tenths; without rounding, sums of them can miss "exactly 10 minutes".
    const apart = Math.round(Math.abs(s.at.bookSeconds - i.at.bookSeconds) * 10) / 10;
    return apart <= ASK_APART_SECONDS ? { ...s, ask: false } : { ...i, ask: true };
  }
  const only = s ?? i;
  return only ? { ...only, ask: false } : null;
}

import type { PublishedManifest } from '../api/library';
import { audioSummary } from './audioChapters';
import { locatePlace, type LocatedPlace } from './place';
import { lastPlaces } from './progress';

/**
 * What the device remembers to show the places of a Book without its manifest, so the Reading tab works
 * offline. Like the places themselves, it is forgotten on sign-out.
 */
export interface Spot {
  title: string;
  chapterCount: number;
  durationSeconds: number;
  /** Absent in what was remembered before Chapters could lack audio: then every Chapter has it. */
  lastAudioChapterNumber?: number;
  audioLater?: boolean;
  audioEndsForNow?: boolean;
  stopped?: LocatedPlace;
  interaction?: LocatedPlace;
  /** When the places last changed, in milliseconds; the newest Book is listed first. */
  at: number;
}

const PREFIX = 'audiobook.spot.';

export function readSpot(bookId: string): Spot | null {
  try {
    const v = JSON.parse(localStorage.getItem(PREFIX + bookId) ?? 'null') as Spot | null;
    return v && v.title !== undefined ? v : null;
  } catch {
    return null;
  }
}

/** The remembered Books, the one with the newest places first. */
export function listSpots(): (Spot & { bookId: string })[] {
  return Object.keys(localStorage)
    .filter((key) => key.startsWith(PREFIX))
    .flatMap((key) => {
      const bookId = key.slice(PREFIX.length);
      const spot = readSpot(bookId);
      return spot ? [{ ...spot, bookId }] : [];
    })
    .sort((a, b) => b.at - a.at);
}

/** Without `at`, the time stays as long as the places are the same: looking at a Book does not move it up. */
export function writeSpot(bookId: string, spot: Omit<Spot, 'at'>, at?: number) {
  const old = readSpot(bookId);
  const same = old && JSON.stringify([old.stopped, old.interaction]) === JSON.stringify([spot.stopped, spot.interaction]);
  try {
    localStorage.setItem(PREFIX + bookId, JSON.stringify({ ...spot, at: at ?? (same ? old.at : Date.now()) }));
  } catch {
    // A full storage loses the memory of the place, nothing else.
  }
}

/** Notes where the places this device knows are in the Book; nothing when it knows none. */
export function noteSpot(manifest: PublishedManifest, at?: number) {
  const places = lastPlaces(manifest.id);
  if (!places) return;
  const { lastAudioChapterNumber, audioLater, endsForNow } = audioSummary(manifest.chapters);
  writeSpot(manifest.id, {
    title: manifest.title,
    chapterCount: manifest.chapters.length,
    durationSeconds: manifest.durationSeconds,
    lastAudioChapterNumber,
    audioLater,
    audioEndsForNow: endsForNow,
    stopped: (places.stopped && locatePlace(manifest, places.stopped)) || undefined,
    interaction: (places.interaction && locatePlace(manifest, places.interaction)) || undefined,
  }, at);
}

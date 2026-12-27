// Where a Bookmark stands in a Book that may have been published again since it was made (spec 035).
import type { Bookmark } from '../api/bookmarks';
import type { ChapterRef, ChapterText, PublishedManifest } from '../api/library';

/** The Sentence ids of a Chapter, in the order of the text. */
export const sentenceIds = (text: ChapterText) => text.paragraphs.flatMap((p) => p.sentences.map((s) => s.id));

/** A Sentence id is a mark of its words, then its position. */
const wordsOf = (sentenceId: string) => sentenceId.split('-')[0];

/**
 * Finds the Sentence a Bookmark opens at: the one with its id; else the nearest with the same words, which have
 * moved; else the one at its position. Null when the Chapter has no Sentence.
 */
export function sentenceFinder(ids: string[]) {
  const known = new Set(ids);
  const places = new Map<string, number[]>();
  ids.forEach((id, i) => {
    const words = wordsOf(id);
    const at = places.get(words);
    if (at) at.push(i);
    else places.set(words, [i]);
  });
  return ({ sentenceId, sentenceIndex }: Pick<Bookmark, 'sentenceId' | 'sentenceIndex'>): string | null => {
    if (known.has(sentenceId)) return sentenceId;
    const same = places.get(wordsOf(sentenceId));
    if (same) return ids[same.reduce((best, i) => (Math.abs(i - sentenceIndex) < Math.abs(best - sentenceIndex) ? i : best))];
    return ids[Math.min(sentenceIndex, ids.length - 1)] ?? null;
  };
}

export interface PlacedBookmark {
  bookmark: Bookmark;
  /** Null when the Chapter is no longer in the Book. */
  chapter: ChapterRef | null;
}

// The times as numbers: the server drops trailing zeros of a second, which changes how the text sorts.
const byTime = (a: Bookmark, b: Bookmark) => Date.parse(a.createdAt) - Date.parse(b.createdAt) || a.text.localeCompare(b.text);

/** In the order of the Book; those whose Chapter is gone come last, the oldest first. */
export function orderBookmarks(manifest: PublishedManifest, bookmarks: Bookmark[]): PlacedBookmark[] {
  const order = new Map(manifest.chapters.map((c, i) => [c.id, i]));
  const at = (b: Bookmark) => order.get(b.chapterId) ?? manifest.chapters.length;
  return [...bookmarks]
    .sort((a, b) =>
      at(a) !== at(b)
        ? at(a) - at(b)
        : order.has(a.chapterId)
          ? a.sentenceIndex - b.sentenceIndex || a.start - b.start || byTime(a, b)
          : byTime(a, b)
    )
    .map((bookmark) => ({ bookmark, chapter: manifest.chapters[at(bookmark)] ?? null }));
}

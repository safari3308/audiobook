import { libraryApi, type ChapterRef, type ChapterText, type PartTiming } from '../api/library';
import { isOutOfDate } from '../lib/offline';
import { chapterSentences } from '../lib/playback';
import { useAsync } from './useAsync';

/** Loads a Chapter's text and the Sentence times of all its Parts (from the offline copy when downloaded). */
export function useChapterContent(bookId: string, chapter: ChapterRef) {
  return useAsync(async () => {
    // A copy from before the Chapter gained or lost its audio holds another text than the new times belong to.
    const outOfDate = isOutOfDate(bookId, chapter);
    const [text, timings] = await Promise.all([
      libraryApi.json<ChapterText>(bookId, `chapters/${chapter.id}.json`, { networkFirst: outOfDate }),
      Promise.all(chapter.parts.map((p) => libraryApi.json<PartTiming>(bookId, p.timing))).catch((err: unknown) => {
        // Offline with only the text stored: it can be read, though not followed.
        if (outOfDate) return [];
        throw err;
      }),
    ]);
    return { text, sentences: chapterSentences(chapter.parts, timings) };
  }, `content:${bookId}:${chapter.id}`);
}

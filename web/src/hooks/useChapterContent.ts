import { libraryApi, type ChapterRef, type ChapterText, type PartTiming } from '../api/library';
import { chapterSentences } from '../lib/playback';
import { useAsync } from './useAsync';

/** Loads a Chapter's text and the Sentence times of all its Parts (from the offline copy when downloaded). */
export function useChapterContent(bookId: string, chapter: ChapterRef) {
  return useAsync(async () => {
    const [text, ...timings] = await Promise.all([
      libraryApi.json<ChapterText>(bookId, `chapters/${chapter.id}.json`),
      ...chapter.parts.map((p) => libraryApi.json<PartTiming>(bookId, p.timing)),
    ]);
    return { text, sentences: chapterSentences(chapter.parts, timings) };
  }, `content:${bookId}:${chapter.id}`);
}

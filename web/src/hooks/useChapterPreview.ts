import { useEffect, useRef } from 'react';
import { narrationApi } from '../api/narration';
import { useAsync } from './useAsync';
import { useNarration } from './useNarration';

/**
 * Loads a Chapter's audio (its Parts and Sentence times) and loads it again when the text changes (`updatedAt`) or
 * when the narration status reports other audio than the one loaded. New data restarts the player, so a status
 * that only confirms the loaded audio must not load anything. `reported` is the audio version the status names,
 * '' for no audio and null while the status is not known.
 */
export function useChapterAudio(bookId: string, chapterId: string, updatedAt: string, reported: string | null) {
  const info = useAsync(() => narrationApi.chapterPreview(bookId, chapterId), `preview:${bookId}:${chapterId}:${updatedAt}`);
  const { reload } = info;
  const settled = reported !== null && info.status !== 'loading';
  const loaded = info.status === 'ready' ? (info.data.audioVersion ?? '') : '';
  const asked = useRef<string | null>(null); // one request per reported version, even if the two never agree
  useEffect(() => {
    if (!settled) return;
    if (reported === loaded) {
      asked.current = null;
    } else if (asked.current !== reported) {
      asked.current = reported;
      reload();
    }
  }, [settled, reported, loaded, reload]);
  return info;
}

/** `useChapterAudio` for a page that does not hold the narration status itself (the Preview). */
export function useChapterPreview(bookId: string, chapterId: string, updatedAt: string) {
  const narration = useNarration(bookId);
  const reported = narration.status === 'ready' ? (narration.data.chapters.find((c) => c.id === chapterId)?.audioVersion ?? '') : null;
  return useChapterAudio(bookId, chapterId, updatedAt, reported);
}

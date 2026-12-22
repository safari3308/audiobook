import { useEffect, useRef } from 'react';
import { narrationApi } from '../api/narration';
import { useAsync } from './useAsync';
import { useNarration } from './useNarration';

/**
 * Loads a Chapter's Preview and loads it again when the text changes (`updatedAt`) or when the narration status
 * reports other audio than the one loaded. New data restarts the player, so a status that only confirms the
 * loaded audio must not load anything.
 */
export function useChapterPreview(bookId: string, chapterId: string, updatedAt: string) {
  const info = useAsync(() => narrationApi.chapterPreview(bookId, chapterId), `preview:${bookId}:${chapterId}:${updatedAt}`);
  const narration = useNarration(bookId);
  const { reload } = info;
  const settled = narration.status === 'ready' && info.status !== 'loading';
  // '' means no audio; the status only says so once it is ready.
  const reported = narration.status === 'ready' ? (narration.data.chapters.find((c) => c.id === chapterId)?.audioVersion ?? '') : '';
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

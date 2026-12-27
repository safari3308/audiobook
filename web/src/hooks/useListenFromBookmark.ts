import { useCallback } from 'react';
import { useNavigate } from 'react-router-dom';
import type { Bookmark } from '../api/bookmarks';
import type { PublishedManifest } from '../api/library';
import { sentenceFinder, sentenceIds } from '../lib/bookmarkPlace';
import { readyListeningAudio } from '../lib/listeningAudio';
import { listeningState } from '../lib/listeningSession';
import { seeServer, type Pending, type SeenRecord } from '../lib/progress';
import { useOnSessionPage } from './useListeningSession';

/** What the Book page showed of the Listener's place, which choosing a Bookmark there takes along. */
export interface Seen {
  record: SeenRecord | null;
  shown?: Pending;
}

/** "Listen from here" of a Bookmark. Call it inside the tap: iOS lets audio start only then. */
export function useListenFromBookmark(manifest: PublishedManifest) {
  const navigate = useNavigate();
  const onPage = useOnSessionPage();
  return useCallback(
    (bookmark: Bookmark, seen?: Seen) => {
      const chapter = manifest.chapters.find((c) => c.id === bookmark.chapterId);
      if (!chapter) return;
      const chapterPage = (id: string) => `/books/${manifest.id}/chapters/${id}`;
      const { session, view } = listeningState();
      const ours = session?.manifest.id === manifest.id;
      // The question about another device comes first: go to it, and start nothing.
      if (ours && view?.conflict) {
        navigate(chapterPage(session.chapter.id));
        return;
      }
      // The session is on the Chapter already, and ignores what travels with a navigation.
      if (ours && session.chapter.id === chapter.id && view?.content) {
        const sentence = sentenceFinder(sentenceIds(view.content.text))(bookmark);
        if (sentence) view.actions.seekToSentence(sentence);
        if (!(onPage && session.chapter.id === chapter.id)) navigate(chapterPage(chapter.id));
        return;
      }
      if (view) view.actions.unlock();
      else readyListeningAudio();
      // Takes its turn before the saves of the next page, which would otherwise meet this record as a conflict.
      if (seen?.record) void seeServer(manifest.id, seen.record.revision, seen.record);
      const place = {
        chapterId: chapter.id,
        part: chapter.parts[0]?.index ?? 1,
        offset: 0,
        sentenceId: bookmark.sentenceId,
        sentenceIndex: bookmark.sentenceIndex,
      };
      navigate(chapterPage(chapter.id), { state: { place, play: true, bookmark: true, shown: seen?.shown } });
    },
    [manifest, navigate, onPage]
  );
}

import { useCallback } from 'react';
import { useNavigate } from 'react-router-dom';
import type { PublishedManifest } from '../api/library';
import type { Place, Progress } from '../api/progress';
import { readyListeningAudio } from '../lib/listeningAudio';
import { listeningState } from '../lib/listeningSession';
import type { ListenAction } from '../lib/place';
import { seeServer } from '../lib/progress';

export interface ContinueTarget {
  bookId: string;
  action: ListenAction;
  /** The Listener has to say which of the two places is meant. */
  ask: boolean;
  /** The place to continue from. */
  place?: Place;
  /** The server's record the place is from. */
  record: Progress | null;
  /** Without it, the Book's page is asked to start the Book: the Reading tab has no manifest. */
  firstChapterId?: string;
}

/** The start of a Book, as a place. */
const startOf = (manifest: PublishedManifest): Place => ({
  chapterId: manifest.chapters[0].id,
  part: manifest.chapters[0].parts[0]?.index ?? 1,
  offset: 0,
  sentenceIndex: 0,
});

/** What a tap on the button of a Book, or on the Book in the Reading tab, does (spec 034, B and C). */
export function useContinue() {
  const navigate = useNavigate();
  return useCallback(
    ({ bookId, action, ask, place, record, firstChapterId }: ContinueTarget) => {
      const chapterPage = (chapterId: string) => `/books/${bookId}/chapters/${chapterId}`;
      const { session, view, played } = listeningState();
      // Opening the session's own Chapter ignores what travels with the navigation, so the session is told.
      if (played && view && session?.manifest.id === bookId) {
        if (action === 'again') {
          view.actions.resume(startOf(session.manifest));
          return;
        }
        if (!view.playing) view.actions.toggle();
        navigate(chapterPage(session.chapter.id));
        return;
      }
      // A session that is about to be replaced readies the element itself, so it knows what became of its audio.
      if (view) view.actions.unlock();
      else readyListeningAudio();
      // Takes its turn before the saves of the next page, which would otherwise meet this record as a conflict.
      if (record) void seeServer(bookId, record.revision, record);
      if (action !== 'continue' || !place) {
        if (firstChapterId) navigate(chapterPage(firstChapterId), { state: { play: true } });
        else navigate(`/books/${bookId}`, { state: { start: true } });
        return;
      }
      // Asked: the Chapter opens without an arrival, so the resume banner offers both places and waits.
      navigate(chapterPage(place.chapterId), ask ? undefined : { state: { place, play: true } });
    },
    [navigate]
  );
}

import { useCallback } from 'react';
import { useNavigate } from 'react-router-dom';
import type { ChapterRef } from '../api/library';
import type { Place } from '../api/progress';
import { listeningAudio, readyListeningAudio } from '../lib/listeningAudio';
import { listeningState } from '../lib/listeningSession';
import type { ListenAction } from '../lib/place';
import { seeServer, type Pending, type SeenRecord } from '../lib/progress';

export interface ContinueTarget {
  bookId: string;
  action: ListenAction;
  /** The Listener has to say which of the two places is meant. */
  ask: boolean;
  /** The place to continue from. */
  place?: Place;
  /** The server's record the place is from, also when the device remembered it. */
  record: SeenRecord | null;
  /** The places on the screen. */
  shown?: Pending;
  /** Without it, the Book's page is asked to start the Book: the Reading tab has no manifest. */
  firstChapterId?: string;
  /** The place could not be fetched and the device does not know it: it is offered, not replaced. */
  unsure?: boolean;
}

/** The start of a Chapter, as a place. */
const startOf = (chapter: ChapterRef): Place => ({
  chapterId: chapter.id,
  part: chapter.parts[0]?.index ?? 1,
  offset: 0,
  sentenceIndex: 0,
});

/** What a tap on the button of a Book, or on the Book in the Reading tab, does (spec 034, B and C). */
export function useContinue() {
  const navigate = useNavigate();
  return useCallback(
    ({ bookId, action, ask, place, record, shown, firstChapterId, unsure }: ContinueTarget) => {
      const chapterPage = (chapterId: string) => `/books/${bookId}/chapters/${chapterId}`;
      const { session, view, played } = listeningState();
      // Opening the session's own Chapter ignores what travels with the navigation, so the session is told.
      if (played && view && session?.manifest.id === bookId) {
        // The question about another device comes first: go to it, and start nothing.
        if (view.conflict) {
          navigate(chapterPage(session.chapter.id));
          return;
        }
        if (action === 'again') {
          view.actions.resume(startOf(session.manifest.chapters[0]));
          return;
        }
        const next = session.manifest.chapters[session.manifest.chapters.findIndex((c) => c.id === session.chapter.id) + 1];
        // Played to its end, as with the Sleep Timer: playing it would start it again, so the Book goes on.
        // The element also says "ended" between two Parts, so the position has to be at the end as well.
        if (next && !view.playing && listeningAudio().ended && view.duration - view.time < 1) {
          view.actions.resume(startOf(next));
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
      if (unsure && firstChapterId) {
        // Without an arrival, the Chapter offers what the server says and saves nothing by itself.
        navigate(chapterPage(firstChapterId));
        return;
      }
      if (action !== 'continue' || !place) {
        if (firstChapterId) navigate(chapterPage(firstChapterId), { state: { play: true, shown } });
        else navigate(`/books/${bookId}`, { state: { start: true, shown } });
        return;
      }
      // Asked: the Chapter opens without an arrival, so the resume banner offers both places and waits.
      navigate(chapterPage(place.chapterId), ask ? undefined : { state: { place, play: true, shown } });
    },
    [navigate]
  );
}

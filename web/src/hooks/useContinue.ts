import { useCallback } from 'react';
import { useNavigate } from 'react-router-dom';
import type { ChapterRef, PublishedManifest } from '../api/library';
import type { Place } from '../api/progress';
import { firstAudio, hasAudio, nextAudio } from '../lib/audioChapters';
import { listeningAudio, readyListeningAudio } from '../lib/listeningAudio';
import { listeningState } from '../lib/listeningSession';
import { atChapterEnd, ENDED_SECONDS, lostAudio, type ListenAction, type LocatedPlace } from '../lib/place';
import { seeServer, type Pending, type SeenRecord } from '../lib/progress';

export interface ContinueTarget {
  bookId: string;
  action: ListenAction;
  /** The Listener has to say which of the two places is meant. */
  ask: boolean;
  /** The place to continue from, and where it is in the Book. */
  place?: Place;
  at?: LocatedPlace;
  lastAudioChapterNumber: number;
  /** Where each of the places on the screen is. */
  located?: { stopped?: LocatedPlace; interaction?: LocatedPlace };
  /** The Reading tab knows of a newer publish than the running session holds. */
  outdated?: boolean;
  /** The server's record the place is from, also when the device remembered it. */
  record: SeenRecord | null;
  /** The places on the screen. */
  shown?: Pending;
  /** Without it, the Book's page is asked to start the Book or to go on: the Reading tab has no manifest. */
  manifest?: PublishedManifest;
  /** The place could not be fetched and the device does not know it: it is offered, not replaced. */
  unsure?: boolean;
}

/** The start of a Chapter, as a place. */
export const startOf = (chapter: ChapterRef): Place => ({
  chapterId: chapter.id,
  part: chapter.parts[0]?.index ?? 1,
  offset: 0,
  sentenceIndex: 0,
});

/** The place with audio to open when the one that counts has none, so that both can still be offered. */
function audiblePlace({ shown, located }: ContinueTarget): Place | undefined {
  const key = (['interaction', 'stopped'] as const).find((k) => located?.[k] && !lostAudio(located[k]));
  return key && shown?.[key];
}

/** What a tap on the button of a Book, or on the Book in the Reading tab, does (spec 034, B and C). */
export function useContinue() {
  const navigate = useNavigate();
  return useCallback(
    (target: ContinueTarget) => {
      const { bookId, action, ask, place, at, lastAudioChapterNumber, record, shown, manifest, outdated, unsure } = target;
      const chapterPage = (chapterId: string) => `/books/${bookId}/chapters/${chapterId}`;
      // A Chapter without audio opens as a text at a Sentence, and no audio is touched for it.
      const read = (chapterId: string, sentenceId: string, sentenceIndex: number) =>
        navigate(chapterPage(chapterId), { state: { show: { sentenceId, sentenceIndex } } });
      const { session, view, played } = listeningState();
      // Opening the session's own Chapter ignores what travels with the navigation, so the session is told.
      if (played && view && session?.manifest.id === bookId) {
        // The question about another device comes first: go to it, and start nothing.
        if (view.conflict) {
          navigate(chapterPage(session.chapter.id));
          return;
        }
        // The page's manifest, or the Reading tab's numbers, may be newer than the session's.
        const stale = manifest ? manifest.publishedAt !== session.manifest.publishedAt : Boolean(outdated);
        // Another Chapter gets a session of its own, which holds the Book as it is now.
        const replace = (chapterId: string, state: unknown) => {
          view.actions.unlock();
          navigate(chapterId ? chapterPage(chapterId) : `/books/${bookId}`, { state });
        };
        const first = firstAudio((manifest ?? session.manifest).chapters);
        if (action === 'again' && first) {
          if (stale && !manifest) {
            // Which Chapter is the first one now, only the Book's page knows. The session ends first, so that
            // it does not answer for that Chapter with what it holds.
            view.actions.close();
            readyListeningAudio();
            navigate(`/books/${bookId}`, { state: { start: true } });
          } else if (stale && first.id !== session.chapter.id) replace(first.id, { place: startOf(first), play: true });
          else view.actions.resume(startOf(first));
          return;
        }
        const next = nextAudio((manifest ?? session.manifest).chapters, session.chapter.id);
        // Played to its end, as with the Sleep Timer: playing it would start it again, so the Book goes on.
        // The element also says "ended" between two Parts, so the position has to be at the end as well.
        const ended = !view.playing && listeningAudio().ended && view.duration - view.time < ENDED_SECONDS;
        if (ended && next) {
          if (stale && manifest) replace(next.id, { place: startOf(next), play: true });
          else view.actions.resume(startOf(next));
          return;
        }
        // Audio after this Chapter that only the newer Book has: its page knows which Chapter that is.
        if (ended && !manifest && at && at.chapterNumber < lastAudioChapterNumber) {
          replace('', { goOn: session.chapter.id });
          return;
        }
        const current = manifest?.chapters.find((c) => c.id === session.chapter.id);
        if (current ? !hasAudio(current) : at && lostAudio(at)) {
          const sentences = view.content?.sentences ?? [];
          read(session.chapter.id, view.activeId ?? '', Math.max(0, sentences.findIndex((s) => s.id === view.activeId)));
          return;
        }
        if (!view.playing) view.actions.toggle();
        navigate(chapterPage(session.chapter.id));
        return;
      }
      // Takes its turn before the saves of the next page, which would otherwise meet this record as a conflict.
      if (record) void seeServer(bookId, record.revision, record);
      const first = manifest && firstAudio(manifest.chapters);
      const goesOn = !(unsure && first) && action === 'continue' && place;
      const offered = goesOn && ask && at && lostAudio(at) ? audiblePlace(target) : undefined;
      if (goesOn && !offered && at && lostAudio(at)) {
        read(place.chapterId, place.sentenceId ?? '', place.sentenceIndex);
        return;
      }
      // A session that is about to be replaced readies the element itself, so it knows what became of its audio.
      if (view) view.actions.unlock();
      else readyListeningAudio();
      if (unsure && first) {
        // Without an arrival, the Chapter offers what the server says and saves nothing by itself.
        navigate(chapterPage(first.id));
        return;
      }
      if (action !== 'continue' || !place) {
        if (first) navigate(chapterPage(first.id), { state: { play: true, shown } });
        else navigate(`/books/${bookId}`, { state: { start: true, shown } });
        return;
      }
      // Asked: the Chapter opens without an arrival, so the resume banner offers both places and waits.
      if (ask) {
        navigate(chapterPage((offered ?? place).chapterId));
        return;
      }
      if (at && atChapterEnd(at) && at.chapterNumber < lastAudioChapterNumber) {
        const next = manifest && nextAudio(manifest.chapters, place.chapterId);
        if (next) navigate(chapterPage(next.id), { state: { place: startOf(next), play: true, shown } });
        else if (!manifest) navigate(`/books/${bookId}`, { state: { goOn: place.chapterId, shown } });
        if (next || !manifest) return;
      }
      navigate(chapterPage(place.chapterId), { state: { place, play: true, shown } });
    },
    [navigate]
  );
}

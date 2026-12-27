import { useEffect, useMemo, useState } from 'react';
import type { PublishedManifest } from '../api/library';
import { progressApi } from '../api/progress';
import { audioSummary, hasAudio } from '../lib/audioChapters';
import { countingPlace, locateTime, type LocatedPlace } from '../lib/place';
import { lastPlaces, readPending, readRevision, rememberedRecord, rememberServer, savesSettled, type Pending, type SeenRecord } from '../lib/progress';
import { noteSpot, readSpot } from '../lib/spot';
import { useListening } from './useListeningSession';

/** How long a page waits for the server before it shows what the device remembers. */
export const PLACE_WAIT_MS = 3000;

interface Known {
  places: Pending | null;
  /** The server's record, when the places are its: a tap on them takes its revision along. */
  record: SeenRecord | null;
  /** The server did not say and the device knows no place, though it has seen one: unknown, not none. */
  unsure: boolean;
}

/**
 * The stored place of a Book, in the order of spec 034, A4: a place that waits to be sent, the server, what the
 * device remembers. It is fixed after 3 seconds, and loaded again when the Book's session ends. Nothing is
 * written to the server. The running session, which comes before all of these, is read by `useSessionPlace`.
 */
export function useBookPlace(manifest: PublishedManifest) {
  const bookId = manifest.id;
  const sessionChapterId = useListening((s) => (s.played && s.session?.manifest.id === bookId ? s.session.chapter.id : null));
  const running = sessionChapterId !== null;
  const [known, setKnown] = useState<Known | null>(null);

  useEffect(() => {
    if (running) return;
    let cancelled = false;
    let done = false;
    // Looking at a Book does not move it up the offline Reading tab.
    const note = (at = readSpot(bookId)?.at ?? 0) => noteSpot(manifest, at);
    const finish = (next: Known) => {
      if (cancelled || done) return;
      done = true;
      clearTimeout(timer);
      setKnown(next);
      note();
    };
    const fromDevice = (answered = false) => {
      const places = lastPlaces(bookId);
      finish({ places, record: rememberedRecord(bookId), unsure: !answered && !places && readRevision(bookId) > 0 });
    };
    const timer = setTimeout(() => fromDevice(), PLACE_WAIT_MS);
    void (async () => {
      // A save under way, such as the one made on closing the player, changes what the server holds.
      await savesSettled(PLACE_WAIT_MS, bookId);
      if (cancelled) return;
      if (readPending(bookId)) return fromDevice();
      try {
        const server = await progressApi.get(bookId);
        if (cancelled) return;
        if (!server || (!server.stopped && !server.interaction)) return fromDevice(true);
        const older = server.revision < readRevision(bookId);
        const taken = await rememberServer(bookId, server.revision, server);
        // Also for a late answer: what is remembered and where it is stay together.
        note(taken ? Date.parse(server.updatedAt) || 0 : undefined);
        if (older || readPending(bookId)) return fromDevice(true);
        finish({ places: server, record: server, unsure: false });
      } catch {
        fromDevice();
      }
    })();
    return () => {
      cancelled = true;
      clearTimeout(timer);
      // The next load starts from nothing: what is shown here is from before the session.
      setKnown(null);
    };
  }, [bookId, manifest, running]);

  const counts = useMemo(() => (known ? countingPlace(manifest, known.places ?? {}) : null), [known, manifest]);
  return { ready: known !== null, counts, places: known?.places ?? undefined, record: known?.record ?? null, unsure: known?.unsure ?? false, sessionChapterId };
}

export interface SessionPlace {
  chapterId: string;
  at: LocatedPlace;
  chapterCount: number;
  durationSeconds: number;
  lastAudioChapterNumber: number;
  audioLater: boolean;
  audioEndsForNow: boolean;
}

/**
 * Where the running session of a Book is; null when there is none. A page with a manifest passes it: it may be
 * newer than the session's, and then the numbers are all its own. It changes several times a second, so only
 * what shows the place may use it.
 */
export function useSessionPlace(bookId: string, page?: PublishedManifest): SessionPlace | null {
  const session = useListening((s) => (s.played && s.session?.manifest.id === bookId ? s.session : null));
  const time = useListening((s) => (session && s.view?.bookId === bookId && s.view.chapterId === session.chapter.id ? s.view.time : 0));
  if (!session) return null;
  const chapterId = session.chapter.id;
  const inPage = page?.chapters.find((c) => c.id === chapterId);
  const manifest = page && inPage ? page : session.manifest;
  // Without audio there is no time in the Chapter.
  const at = locateTime(manifest, chapterId, inPage && !hasAudio(inPage) ? 0 : time);
  if (!at) return null;
  const { lastAudioChapterNumber, audioLater, endsForNow } = audioSummary(manifest.chapters);
  return { chapterId, at, chapterCount: manifest.chapters.length, durationSeconds: manifest.durationSeconds, lastAudioChapterNumber, audioLater, audioEndsForNow: endsForNow };
}

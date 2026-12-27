import { useEffect, useMemo, useState } from 'react';
import type { PublishedManifest } from '../api/library';
import { progressApi, type Progress } from '../api/progress';
import { countingPlace, locateTime, type LocatedPlace } from '../lib/place';
import { lastPlaces, readPending, readRevision, rememberServer, savesSettled, type Pending } from '../lib/progress';
import { noteSpot } from '../lib/spot';
import { useListening } from './useListeningSession';

/** How long a page waits for the server before it shows what the device remembers. */
export const PLACE_WAIT_MS = 3000;

interface Known {
  places: Pending | null;
  /** The server's record, when the places are its: a tap on them takes its revision along. */
  record: Progress | null;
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
    const finish = (next: Known) => {
      if (cancelled || done) return;
      done = true;
      clearTimeout(timer);
      setKnown(next);
      noteSpot(manifest);
    };
    const fromDevice = () => finish({ places: lastPlaces(bookId), record: null });
    const timer = setTimeout(fromDevice, PLACE_WAIT_MS);
    void (async () => {
      // A save under way, such as the one made on closing the player, changes what the server holds.
      await savesSettled(PLACE_WAIT_MS, bookId);
      if (cancelled) return;
      if (readPending(bookId)) return fromDevice();
      try {
        const server = await progressApi.get(bookId);
        if (cancelled) return;
        if (!server || (!server.stopped && !server.interaction)) return fromDevice();
        const older = server.revision < readRevision(bookId);
        await rememberServer(bookId, server.revision, server);
        noteSpot(manifest); // also for a late answer: what is remembered and where it is stay together
        if (older || readPending(bookId)) return fromDevice();
        finish({ places: server, record: server });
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
  return { ready: known !== null, counts, record: known?.record ?? null, sessionChapterId };
}

export interface SessionPlace {
  at: LocatedPlace;
  chapterCount: number;
  durationSeconds: number;
}

/**
 * Where the running session of a Book is; null when there is none. It changes several times a second, so only
 * what shows the place may use it.
 */
export function useSessionPlace(bookId: string): SessionPlace | null {
  const session = useListening((s) => (s.played && s.session?.manifest.id === bookId ? s.session : null));
  const time = useListening((s) => (session && s.view?.bookId === bookId && s.view.chapterId === session.chapter.id ? s.view.time : 0));
  const at = session ? locateTime(session.manifest, session.chapter.id, time) : null;
  return session && at ? { at, chapterCount: session.manifest.chapters.length, durationSeconds: session.manifest.durationSeconds } : null;
}

import { useCallback, useEffect, useRef, useState } from 'react';
import type { ChapterRef, PublishedManifest, TimedSentence } from '../api/library';
import { progressApi, type Place, type Progress } from '../api/progress';
import { activeSentence } from '../lib/playback';
import { adoptRevision, flushPending, keepLocal, OPEN_WAIT_MS, placeAt, readPending, savePlace, savesSettled, seeServer } from '../lib/progress';

/** How often the place is saved while audio plays. */
export const SAVE_EVERY_MS = 15_000;

export interface Offer {
  /** Where the Listener last touched the app, and where audio actually stopped; the first is offered first. */
  interaction?: Place;
  stopped?: Place;
}

interface Options {
  manifest: PublishedManifest;
  chapter: ChapterRef;
  sentences: TimedSentence[];
  time: number;
  playing: boolean;
  /** Pauses audio when another device has moved on. */
  pause: () => void;
  /** Offer to continue from the saved place. False when the Listener already chose where to be. */
  offerResume?: boolean;
}

/**
 * Keeps this Listener's Progress for the Book in step with the server (ADR-0004): saves every 15 seconds
 * while playing and on every Listener action, queues while offline, and surfaces a conflict instead of
 * overwriting a newer place.
 */
export function useProgress({ manifest, chapter, sentences, time, playing, pause, offerResume = true }: Options) {
  const bookId = manifest.id;
  const [offer, setOffer] = useState<Offer | null>(null);
  const [conflict, setConflict] = useState<Progress | null>(null);
  const latest = useRef({ chapter, sentences, time, playing });
  const conflicted = useRef(false);
  // The Listener has done something here: a saved place that arrives later must not be offered any more.
  const acted = useRef(false);
  const pauseRef = useRef(pause);
  // False once the Chapter is gone: a late answer must not pause the audio that replaced it.
  const alive = useRef(true);
  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);
  useEffect(() => {
    latest.current = { chapter, sentences, time, playing };
    pauseRef.current = pause;
  });

  const place = useCallback((at?: number): Place => {
    const { chapter: c, sentences: s, time: t } = latest.current;
    const when = at ?? t;
    return placeAt(c, when, s, activeSentence(s, when));
  }, []);

  const run = useCallback(
    async (patch: { stopped?: Place; interaction?: Place }) => {
      if (conflicted.current) return;
      try {
        const out = await savePlace(bookId, patch);
        // The place stays queued, so whoever opens the Book next asks the question.
        if (out.kind === 'conflict' && alive.current) {
          conflicted.current = true;
          pauseRef.current();
          setConflict(out.current);
        }
      } catch {
        // A refused or failed save is retried by the next one; listening is never interrupted for it.
      }
    },
    [bookId]
  );

  /** Saves after something the Listener did (play, pause, seek, chapter change). `at` is the target time of a seek. */
  const interact = useCallback(
    (at?: number) => {
      acted.current = true;
      setOffer(null);
      const p = place(at);
      void run({ stopped: p, interaction: p });
    },
    [place, run]
  );

  // Open: learn the server's place, send anything queued offline, and offer to resume.
  useEffect(() => {
    let cancelled = false;
    conflicted.current = false;
    void (async () => {
      // A save under way, such as the one made on leaving this Book, changes what the server holds.
      await savesSettled(OPEN_WAIT_MS, bookId);
      if (cancelled || conflicted.current) return;
      try {
        const server = await progressApi.get(bookId);
        if (cancelled) return;
        if (server) {
          const queued = readPending(bookId);
          if (queued) {
            const out = await flushPending(bookId);
            if (out?.kind === 'conflict') {
              conflicted.current = true;
              setConflict(out.current);
              return;
            }
          } else {
            // Not awaited: it takes its turn behind a save that is still hanging, and the offer need not wait.
            void seeServer(bookId, server.revision);
          }
          if (offerResume && !acted.current && (server.interaction || server.stopped)) setOffer({ interaction: server.interaction, stopped: server.stopped });
        } else if (readPending(bookId)) {
          void flushPending(bookId);
        }
      } catch {
        // Offline or signed out: listening still works and places are queued.
      }
    })();
    const online = () => void flushPending(bookId).catch(() => undefined);
    window.addEventListener('online', online);
    return () => {
      cancelled = true;
      window.removeEventListener('online', online);
    };
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [bookId]);

  // While audio plays, save where it is.
  useEffect(() => {
    if (!playing) return;
    const id = setInterval(() => void run({ stopped: place() }), SAVE_EVERY_MS);
    return () => clearInterval(id);
  }, [playing, place, run]);

  // When audio stops for any reason, save where it stopped.
  const wasPlaying = useRef(false);
  useEffect(() => {
    if (wasPlaying.current && !playing) void run({ stopped: place() });
    wasPlaying.current = playing;
  }, [playing, place, run]);

  /**
   * Call before this Chapter goes away: the effect above does not run then. Saves where audio is, unless the
   * stop has been saved already.
   */
  const leave = useCallback(
    (at: number) => {
      if (!wasPlaying.current && !latest.current.playing) return;
      wasPlaying.current = false;
      latest.current = { ...latest.current, playing: false };
      void run({ stopped: place(at) });
    },
    [place, run]
  );

  /** The Listener closes the session: what `interact` does, and nothing more to save on the way out. */
  const close = useCallback(
    (at: number) => {
      wasPlaying.current = false;
      latest.current = { ...latest.current, playing: false };
      interact(at);
    },
    [interact]
  );

  const jumpTarget = conflict ? (conflict.interaction ?? conflict.stopped ?? null) : null;

  /** The Listener accepts the other device's place: take its revision and drop ours. */
  const acceptOther = useCallback(() => {
    if (!conflict) return null;
    adoptRevision(bookId, conflict.revision);
    conflicted.current = false;
    setConflict(null);
    return conflict.interaction ?? conflict.stopped ?? null;
  }, [bookId, conflict]);

  /** The Listener keeps this device's place: the next save carries the fresh revision and wins. */
  const keepMine = useCallback(() => {
    if (!conflict) return;
    keepLocal(bookId, conflict.revision);
    conflicted.current = false;
    setConflict(null);
    const p = place();
    void run({ stopped: p, interaction: p });
  }, [bookId, conflict, place, run]);

  return { offer, dismissOffer: () => setOffer(null), conflict, jumpTarget, acceptOther, keepMine, interact, leave, close };
}

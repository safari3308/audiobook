import { useEffect, useState } from 'react';
import { useLingui } from '@lingui/react/macro';
import { libraryApi } from '../api/library';
import { progressApi, type ListedProgress, type Place } from '../api/progress';
import { counting } from '../lib/place';
import { listeningState } from '../lib/listeningSession';
import { seriesNeighbors } from '../lib/series';
import { lastPlaces, pendingBooks, readPending, readRevision, rememberedRecord, rememberServer, savesSettled, type Pending, type SeenRecord } from '../lib/progress';
import { listSpots, readSpot, writeSpot, type Spot } from '../lib/spot';
import { useListening } from './useListeningSession';
import { PLACE_WAIT_MS } from './useBookPlace';

/** One Book of the Reading tab. */
export interface ReadingEntry {
  bookId: string;
  title: string;
  /** Where the places are; absent when neither the server nor the device can say. */
  spot?: Omit<Spot, 'at'>;
  /** The place that counts, and whether the Listener has to be asked. */
  place?: Place;
  ask: boolean;
  record: SeenRecord | null;
  /** The places the entry shows. */
  shown?: Pending;
  /** The Chapter to open when there is no `spot` to decide from. */
  chapterId?: string;
  /** Next Book in the same Series, when published in the Library. */
  nextBook?: { id: string; title: string } | null;
}

/** Applies the rule of spec 034, A1, to the places of one source. */
function entry(bookId: string, spot: Omit<Spot, 'at'>, places: Pending | null, record: SeenRecord | null): ReadingEntry {
  const counts = counting(spot.stopped, spot.interaction);
  const shown = places ? { stopped: places.stopped, interaction: places.interaction } : undefined;
  return { bookId, title: spot.title, spot, place: counts ? places?.[counts.from] : undefined, ask: Boolean(counts?.ask), record, shown };
}

function fromRecord(record: ListedProgress, title: string): ReadingEntry | null {
  const { bookId, revision, book } = record;
  const anywhere = record.interaction ?? record.stopped;
  if (!anywhere) return null;
  // Remembered in any case (A3); what waits here or is newer here is not overwritten.
  const taken = rememberServer(bookId, revision, record);
  const newerHere = readPending(bookId) !== null || revision < readRevision(bookId);
  if (newerHere) {
    const spot = readSpot(bookId);
    const places = lastPlaces(bookId);
    if (spot) return entry(bookId, { ...spot, title }, places, rememberedRecord(bookId));
    // The record is older than what is here: the Chapter opens without an arrival and offers the newer place.
    return { bookId, title, ask: false, record: null, chapterId: (places?.interaction ?? places?.stopped ?? anywhere).chapterId };
  }
  if (!book) return { bookId, title, ask: false, record: null, chapterId: anywhere.chapterId };
  const { chapterCount, durationSeconds, lastAudioChapterNumber, audioLater, audioEndsForNow, stopped, interaction } = book;
  const spot = { title, chapterCount, durationSeconds, lastAudioChapterNumber, audioLater, audioEndsForNow, stopped, interaction };
  // The spot follows the places: only when its turn comes is it known that the record still stands.
  void taken.then((ok) => ok && writeSpot(bookId, spot, Date.parse(record.updatedAt) || undefined));
  return entry(bookId, spot, record, record);
}

/** A Book of which only this device can speak: a queued place, or the session that is running. */
function fromHere(bookId: string, title: string): ReadingEntry | null {
  const spot = readSpot(bookId);
  const places = lastPlaces(bookId);
  if (spot) return entry(bookId, { ...spot, title }, places, rememberedRecord(bookId));
  const { session } = listeningState();
  const chapterId = (places?.interaction ?? places?.stopped)?.chapterId ?? (session?.manifest.id === bookId ? session.chapter.id : undefined);
  return chapterId ? { bookId, title, ask: false, record: null, chapterId } : null;
}

/** What the device remembers: every Book it can place, and at least the one listened to last. */
function fromDevice(): ReadingEntry[] {
  const entries = listSpots().map((s) => entry(s.bookId, s, lastPlaces(s.bookId), rememberedRecord(s.bookId)));
  try {
    const last = JSON.parse(localStorage.getItem('audiobook.last') ?? 'null') as { bookId?: string; chapterId?: string; title: string } | null;
    if (last?.bookId && last.chapterId && !entries.some((e) => e.bookId === last.bookId)) {
      entries.push({ bookId: last.bookId, title: last.title, ask: false, record: null, chapterId: last.chapterId });
    }
  } catch {
    // A broken note of the last Chapter is no note.
  }
  return entries;
}

/**
 * The Books this Listener has started, newest first, from the server without any manifest; from the device when
 * the server cannot be asked, or has not answered in 3 seconds and the device knows some. A later answer only
 * adds the Books that were not listed. Null while unknown.
 */
export function useReadingList(): ReadingEntry[] | null {
  const { i18n } = useLingui();
  const locale = i18n.locale;
  // The session comes before every stored place, so the list is loaded again when it ends.
  const running = useListening((s) => (s.played ? (s.session?.manifest.id ?? null) : null));
  const [entries, setEntries] = useState<ReadingEntry[] | null>(null);

  useEffect(() => {
    let cancelled = false;
    let shown: ReadingEntry[] | null = null;
    const finish = (next: ReadingEntry[]) => {
      if (cancelled) return;
      clearTimeout(timer);
      // What is on the screen does not change under a finger; Books it did not have go at its end.
      shown = shown ? [...shown, ...next.filter((n) => !shown!.some((s) => s.bookId === n.bookId))] : next;
      setEntries(shown);
    };
    const timer = setTimeout(() => {
      const known = fromDevice();
      // With nothing to show, "not started" would be a guess: the answer is waited for.
      if (known.length > 0) finish(known);
    }, PLACE_WAIT_MS);
    void (async () => {
      await savesSettled(PLACE_WAIT_MS);
      if (cancelled) return;
      try {
        const [progress, library] = await Promise.all([progressApi.list(), libraryApi.list()]);
        if (cancelled) return;
        const byId = new Map(library.map((b) => [b.id, b]));
        const nextFor = (id: string) => {
          const item = byId.get(id);
          if (!item?.series) return null;
          const next = seriesNeighbors(library, item, locale).next;
          return next ? { id: next.id, title: next.title } : null;
        };
        const listed = new Set(progress.map((record) => record.bookId));
        // What the server does not have yet is newer than all it has.
        const unsent = [...new Set([...(running === null ? [] : [running]), ...pendingBooks()])].filter((id) => !listed.has(id));
        finish([
          ...unsent.flatMap((id) => {
            const item = byId.get(id);
            const built = item !== undefined ? fromHere(id, item.title) : null;
            return built ? [{ ...built, nextBook: nextFor(id) }] : [];
          }),
          ...progress.flatMap((record) => {
            const item = byId.get(record.bookId);
            const built = item !== undefined ? fromRecord(record, item.title) : null;
            return built ? [{ ...built, nextBook: nextFor(record.bookId) }] : [];
          }),
        ]);
      } catch {
        finish(fromDevice());
      }
    })();
    return () => {
      cancelled = true;
      clearTimeout(timer);
      // What is shown is from before the session started or ended.
      setEntries(null);
    };
  }, [running, locale]);

  return entries;
}

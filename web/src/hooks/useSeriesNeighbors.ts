import { useEffect, useState } from 'react';
import { libraryApi, type LibraryItem } from '../api/library';
import { normalizeSeriesName, seriesNeighbors, type SeriesBook } from '../lib/series';

interface Neighbors {
  prev: LibraryItem | null;
  next: LibraryItem | null;
}

const EMPTY: Neighbors = { prev: null, next: null };

/**
 * Looks up previous and next Books in the same Series from the Hosting Library.
 * Skips the request when the Book has no Series, and fails quietly when offline or unavailable.
 */
export function useSeriesNeighbors(book: SeriesBook, enabled = true, locale?: string): Neighbors {
  const series = normalizeSeriesName(book.series);
  const [neighbors, setNeighbors] = useState<Neighbors>(EMPTY);

  useEffect(() => {
    if (!enabled || !series) {
      setNeighbors(EMPTY);
      return;
    }
    let cancelled = false;
    libraryApi
      .list()
      .then((items) => {
        if (!cancelled) setNeighbors(seriesNeighbors(items, { id: book.id, title: book.title, series, seriesIndex: book.seriesIndex }, locale));
      })
      .catch(() => {
        if (!cancelled) setNeighbors(EMPTY);
      });
    return () => {
      cancelled = true;
    };
  }, [enabled, series, book.id, book.title, book.seriesIndex, locale]);

  return neighbors;
}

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
  const requestKey = enabled && series ? `${book.id}\0${series}\0${book.seriesIndex ?? 0}\0${locale ?? ''}` : '';
  const [state, setState] = useState<{ key: string; neighbors: Neighbors }>({ key: '', neighbors: EMPTY });

  useEffect(() => {
    if (!requestKey) return;
    let cancelled = false;
    libraryApi
      .list()
      .then((items) => {
        if (!cancelled) {
          setState({
            key: requestKey,
            neighbors: seriesNeighbors(items, { id: book.id, title: book.title, series, seriesIndex: book.seriesIndex }, locale),
          });
        }
      })
      .catch(() => {
        if (!cancelled) setState({ key: requestKey, neighbors: EMPTY });
      });
    return () => {
      cancelled = true;
    };
  }, [requestKey, book.id, book.title, series, book.seriesIndex, locale]);

  return requestKey && state.key === requestKey ? state.neighbors : EMPTY;
}

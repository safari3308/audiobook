import { useEffect, useRef, useState } from 'react';
import { booksApi, type Version, type VersionInfo } from '../api/books';

const messageOf = (err: unknown) => (err instanceof Error ? err.message : String(err));

/** The kept Versions of a Chapter, and the one chosen among them. Only the latest choice is answered. */
export function useChapterVersions(bookId: string, chapterId: string, initialError = '') {
  const [list, setList] = useState<VersionInfo[] | null>(null);
  const [chosen, setChosen] = useState<Version | null>(null);
  const [error, setError] = useState(initialError);
  /** The number of the Version asked for; 0 once the list is left. */
  const wanted = useRef(0);

  useEffect(() => {
    let cancelled = false;
    booksApi
      .versions(bookId, chapterId)
      .then((v) => !cancelled && setList(v))
      .catch((err: unknown) => !cancelled && setError(messageOf(err)));
    return () => {
      cancelled = true;
      wanted.current = 0;
    };
  }, [bookId, chapterId]);

  function choose(n: number) {
    wanted.current = n;
    setError('');
    booksApi
      .version(bookId, chapterId, n)
      .then((v) => wanted.current === n && setChosen(v))
      .catch((err: unknown) => wanted.current === n && setError(messageOf(err)));
  }

  return { list, chosen, choose, error, setError };
}

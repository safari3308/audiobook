import { useCallback, useEffect, useState } from 'react';

export const STATUS_MS = 3000;

/** A short word about what was just done, gone after a few seconds. Saying the same again starts over. */
export function useStatus<T>(): [T | null, (word: T) => void] {
  const [status, setStatus] = useState<{ word: T | null; n: number }>({ word: null, n: 0 });
  const say = useCallback((word: T) => setStatus((s) => ({ word, n: s.n + 1 })), []);
  useEffect(() => {
    if (status.word === null) return;
    const id = setTimeout(() => setStatus((s) => ({ ...s, word: null })), STATUS_MS);
    return () => clearTimeout(id);
  }, [status.n, status.word]);
  return [status.word, say];
}

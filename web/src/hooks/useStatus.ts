import { useCallback, useEffect, useState } from 'react';

export const STATUS_MS = 3000;

/** A short word about what was just done, gone after a few seconds. */
export function useStatus(): [string, (message: string) => void] {
  const [status, setStatus] = useState({ message: '', n: 0 });
  const say = useCallback((message: string) => setStatus((s) => ({ message, n: s.n + 1 })), []);
  useEffect(() => {
    if (!status.message) return;
    const id = setTimeout(() => setStatus((s) => ({ ...s, message: '' })), STATUS_MS);
    return () => clearTimeout(id);
  }, [status.n, status.message]);
  return [status.message, say];
}

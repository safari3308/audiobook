import { useCallback, useEffect, useRef, useState } from 'react';
import { onSignedIn } from '../lib/session';

export type AsyncState<T> =
  | { status: 'loading' }
  /** `failure` says why a later load failed; `data` is then from the one before. */
  | { status: 'ready'; data: T; failure?: string }
  | { status: 'error'; message: string; error?: unknown };

/**
 * Runs `load` on mount and whenever `key` changes; `reload` runs it again. With `keep`, a reload that fails leaves
 * the data on screen, and data of another key is never answered.
 */
export function useAsync<T>(load: () => Promise<T>, key: string, { keep = false } = {}): AsyncState<T> & { reload: () => void } {
  const [state, setState] = useState<AsyncState<T> & { key?: string }>({ status: 'loading' });
  const [tick, setTick] = useState(0);
  const loadRef = useRef(load);
  useEffect(() => {
    loadRef.current = load;
  });

  useEffect(() => {
    let cancelled = false;
    loadRef
      .current()
      .then((data) => {
        if (!cancelled) setState({ status: 'ready', data, key });
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        const message = err instanceof Error ? err.message : String(err);
        setState((was) => (keep && was.status === 'ready' && was.key === key ? { ...was, failure: message } : { status: 'error', message, error: err, key }));
      });
    return () => {
      cancelled = true;
    };
  }, [key, tick, keep]);

  const reload = useCallback(() => setTick((n) => n + 1), []);
  // What failed while the session was ended is loaded again after signing in.
  const failed = state.status === 'error' || (state.status === 'ready' && state.failure !== undefined);
  useEffect(() => (failed ? onSignedIn(reload) : undefined), [failed, reload]);

  if (keep && state.key !== key) return { status: 'loading', reload };
  return { ...state, reload };
}

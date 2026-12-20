import { useEffect, useState } from 'react';
import { fetchMe, type MeState } from '../api/auth';
import { rememberListener } from '../lib/progress';

/** Asks the server who is signed in, once. */
export function useMe(): MeState | { status: 'loading' } {
  const [state, setState] = useState<MeState | { status: 'loading' }>({ status: 'loading' });
  useEffect(() => {
    const controller = new AbortController();
    void fetchMe(controller.signal).then((s) => {
      if (controller.signal.aborted) return;
      if (s.status === 'signed-in') rememberListener(s.me.sub);
      setState(s);
    });
    return () => controller.abort();
  }, []);
  return state;
}

import { useEffect, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import type { Arrival } from '../lib/listeningSession';

/**
 * What travelled with the navigation to a Chapter page: keep playing, go to a chosen place or show a Sentence.
 * Read once and then removed from the history entry, so a reload does not repeat it.
 */
export function useArrival(): Arrival | null {
  const navigate = useNavigate();
  const location = useLocation();
  const [arrived] = useState(() => (location.state as Arrival | null) ?? null);
  useEffect(() => {
    if (arrived) navigate(location.pathname, { replace: true, state: null });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return arrived;
}

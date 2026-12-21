import { useEffect, useRef } from 'react';

/** Calls `onEnd` once each time a running job stops (done, failed or paused), not on first render. Keep `onEnd` stable or not: it is read through a ref. */
export function useOnJobEnd(running: boolean, onEnd: () => void) {
  const was = useRef(running);
  const latest = useRef(onEnd);
  useEffect(() => {
    latest.current = onEnd;
  });
  useEffect(() => {
    if (was.current && !running) latest.current();
    was.current = running;
  }, [running]);
}

import { useEffect, useRef } from 'react';
import { narrationApi } from '../api/narration';
import { useAsync } from './useAsync';

const POLL_MS = 1500;

/** Loads narration state and keeps refreshing it while a job is running, also after a failed poll. */
export function useNarration(bookId: string) {
  const state = useAsync(() => narrationApi.get(bookId), `narration:${bookId}`);
  const { reload } = state;
  const wasRunning = useRef(false);
  const running = state.status === 'ready' && state.data.job?.state === 'running';

  useEffect(() => {
    if (state.status === 'ready') wasRunning.current = running;
  }, [state.status, running]);

  const retry = state.status === 'error' && wasRunning.current;

  useEffect(() => {
    if (!running && !retry) return;
    const timer = setTimeout(reload, POLL_MS);
    return () => clearTimeout(timer);
  }, [running, retry, state, reload]);

  return state;
}

import { useEffect } from 'react';
import { narrationApi } from '../api/narration';
import { useAsync } from './useAsync';

const POLL_MS = 1500;

/** Loads narration state and keeps refreshing it while a job is running. */
export function useNarration(bookId: string) {
  const state = useAsync(() => narrationApi.get(bookId), `narration:${bookId}`);
  const { reload } = state;
  const running = state.status === 'ready' && state.data.job?.state === 'running';

  useEffect(() => {
    if (!running) return;
    const timer = setTimeout(reload, POLL_MS);
    return () => clearTimeout(timer);
  }, [running, state, reload]);

  return state;
}

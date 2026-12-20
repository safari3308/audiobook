import { useEffect } from 'react';
import { publishApi } from '../api/publish';
import { useAsync } from './useAsync';

const POLL_MS = 1000;

/** Loads the publish status of a book and keeps refreshing it while a job is running. */
export function usePublishStatus(bookId: string) {
  const state = useAsync(() => publishApi.status(bookId), `publish:${bookId}`);
  const { reload } = state;
  const running = state.status === 'ready' && state.data.job?.state === 'running';

  useEffect(() => {
    if (!running) return;
    const timer = setTimeout(reload, POLL_MS);
    return () => clearTimeout(timer);
  }, [running, state, reload]);

  return state;
}

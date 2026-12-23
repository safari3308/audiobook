import { useEffect, useState } from 'react';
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

/**
 * Whether a Publish of the book runs now. It is asked again when `recheck` changes, and while one runs. A Studio
 * that has no Hosting to publish to is never asked for the status.
 */
export function usePublishRunning(bookId: string, recheck: string): boolean {
  const [running, setRunning] = useState(false);
  useEffect(() => {
    let over = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    async function ask() {
      try {
        if (!(await publishApi.config()).configured) return;
        const now = (await publishApi.status(bookId)).job?.state === 'running';
        if (over) return;
        setRunning(now);
        if (now) timer = setTimeout(() => void ask(), POLL_MS);
      } catch {
        // the server still refuses a command while a publish runs
      }
    }
    void ask();
    return () => {
      over = true;
      clearTimeout(timer);
    };
  }, [bookId, recheck]);
  return running;
}

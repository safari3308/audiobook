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
 * Whether a Publish of the book runs now: the one answer for every command that a Publish holds back. It asks
 * the server when `recheck` changes and keeps asking while a job runs, also after a request that failed.
 * `note` takes what somebody else, such as the Publish panel, has just learnt.
 */
export function usePublishRunning(bookId: string, recheck: string) {
  const [running, setRunning] = useState(false);
  useEffect(() => {
    let over = false;
    publishApi.job(bookId).then(
      (r) => {
        if (!over) setRunning(r.job?.state === 'running');
      },
      () => {} // asked again at the next change; the server refuses a command while a publish runs
    );
    return () => {
      over = true;
    };
  }, [bookId, recheck]);
  useEffect(() => {
    if (!running) return;
    let over = false;
    let timer: ReturnType<typeof setTimeout>;
    function ask() {
      timer = setTimeout(() => {
        publishApi.job(bookId).then(
          (r) => {
            if (over) return;
            if (r.job?.state === 'running') ask();
            else setRunning(false);
          },
          () => {
            if (!over) ask();
          }
        );
      }, POLL_MS);
    }
    ask();
    return () => {
      over = true;
      clearTimeout(timer);
    };
  }, [bookId, running]);
  return { running, note: setRunning };
}

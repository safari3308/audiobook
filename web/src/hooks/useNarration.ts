import { useEffect, useRef } from 'react';
import { narrationApi } from '../api/narration';
import { useStudioEvents } from '../lib/studioEvents';
import { useAsync } from './useAsync';

const POLL_MS = 1500;
/** While the stream is open it carries the news; this slow poll only repairs events a slow client missed. */
const SAFETY_POLL_MS = 10000;

/**
 * Loads narration state and keeps it fresh: it reloads on every Narration Feed event of this book, and
 * polls (fast when the stream is down, slowly as a safety net when it is up) while a job is running.
 */
export function useNarration(bookId: string) {
  const state = useAsync(() => narrationApi.get(bookId), `narration:${bookId}`);
  const { reload } = state;
  const { events, connected } = useStudioEvents();
  const wasRunning = useRef(false);
  const running = state.status === 'ready' && state.data.job?.state === 'running';

  useEffect(() => {
    if (state.status === 'ready') wasRunning.current = running;
  }, [state.status, running]);

  const retry = state.status === 'error' && wasRunning.current;

  // The newest event of this book (cleared events do not name a book).
  const newest = [...events].reverse().find((e) => e.bookId === bookId)?.seq;
  const seen = useRef<number | undefined>(undefined);
  useEffect(() => {
    if (newest !== undefined && newest !== seen.current) reload();
    seen.current = newest;
  }, [newest, reload]);

  useEffect(() => {
    if (!running && !retry) return;
    const timer = setTimeout(reload, connected ? SAFETY_POLL_MS : POLL_MS);
    return () => clearTimeout(timer);
  }, [running, retry, connected, state, reload]);

  return state;
}

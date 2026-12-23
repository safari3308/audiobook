import { useEffect, useRef } from 'react';
import { narrationApi } from '../api/narration';
import { useStudioEvents } from '../lib/studioEvents';
import { useAsync } from './useAsync';

const POLL_MS = 1500;
const RELOAD_KINDS = new Set(['job-started', 'chapter-done', 'chapter-failed', 'job-ended', 'audio-cleared']);
/** While the stream is open it carries the news; this slow poll only repairs events a slow client missed. */
const SAFETY_POLL_MS = 10000;

function lastWhere<T>(items: T[], test: (item: T) => boolean): T | undefined {
  for (let i = items.length - 1; i >= 0; i--) if (test(items[i])) return items[i];
  return undefined;
}

/**
 * Loads narration state and keeps it fresh: it reloads on every narration entry of this book in the Console, and
 * polls (fast when the stream is down, slowly as a safety net when it is up) while a job is running.
 */
export function useNarration(bookId: string) {
  const state = useAsync(() => narrationApi.get(bookId), `narration:${bookId}`, { keep: true });
  const { reload } = state;
  const { events, cleared, run, connected } = useStudioEvents();
  const wasRunning = useRef(false);
  const running = state.status === 'ready' && state.data.job?.state === 'running';

  useEffect(() => {
    if (state.status === 'ready') wasRunning.current = running;
  }, [state.status, running]);

  // A failed reload keeps the last state on screen and is tried again, as a failed first load of a running job is.
  const retry = state.status === 'ready' ? Boolean(state.failure) : state.status === 'error' && wasRunning.current;

  const mine = events.filter((e) => e.bookId === bookId);
  // Chunk events only move the progress counters, which ride on the event's job snapshot; the full
  // state is fetched when something that changes it happens.
  const newest = lastWhere(mine, (e) => RELOAD_KINDS.has(e.kind))?.seq;
  const seen = useRef({ run, newest }); // events already in the store when this view mounts need no extra fetch
  useEffect(() => {
    const before = seen.current;
    seen.current = { run, newest };
    // Studio restarted: its numbers start over and whatever was running is gone.
    const restarted = before.run !== '' && run !== before.run;
    if (restarted || (newest !== undefined && (newest !== before.newest || run !== before.run))) reload();
  }, [run, newest, reload]);

  useEffect(() => {
    if (!running && !retry) return;
    const timer = setTimeout(reload, connected ? SAFETY_POLL_MS : POLL_MS);
    return () => clearTimeout(timer);
  }, [running, retry, connected, state, reload]);

  // Progress counters come from the newest event's job snapshot, so they move on every chunk.
  const live = (lastWhere(mine, (e) => !!e.job) ?? lastWhere(cleared, (e) => e.bookId === bookId && !!e.job))?.job;
  // A snapshot of another job is older than what was loaded, or news the reload brings.
  if (state.status === 'ready' && live && state.data.job?.state === 'running' && live.id === state.data.job.id) {
    return { ...state, data: { ...state.data, job: live } };
  }
  return state;
}

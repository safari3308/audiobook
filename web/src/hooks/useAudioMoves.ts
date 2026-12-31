import { useCallback, useEffect, useRef, useState } from 'react';
import { AdminError, adminApi, type AudioMove, type Refusal } from '../api/admin';
import { onAdminMoves, useAdminEvents } from '../lib/adminEvents';
import { useVisible } from './useVisible';

const POLL_MS = 3_000;

export const isActive = (move: AudioMove): boolean => move.state === 'queued' || move.state === 'copying';

const refusalOf = (err: unknown): Refusal =>
  err instanceof AdminError ? { error: err.reason, code: err.code, storage: err.storage } : { error: '' };

export interface AudioMoves {
  /** False with one Storage: there are no moves. */
  enabled: boolean;
  /** Null until Hosting answered. */
  moves: AudioMove[] | null;
  /** The newest question about the moves went unanswered. */
  unanswered: boolean;
  starting: boolean;
  /** The moves under way that were asked to be cancelled. */
  cancelling: number[];
  /** The Books the last request to move did not take, each with why. */
  refused: (Refusal & { book?: string })[];
  /** Why the last Continue or Cancel did not work. */
  failed: Refusal | null;
  start: (books: string[], to: string) => Promise<AudioMoves['refused']>;
  resume: (id: number) => Promise<void>;
  cancel: (id: number) => Promise<void>;
  reload: () => Promise<void>;
}

/**
 * The queue of moves on the Admin page. It polls while a move is queued or copying and the page is visible; a
 * poll costs Hosting no storage request. `onChange` is called when a move has ended or stopped, because the
 * Books and Storages are then different.
 */
export function useAudioMoves(enabled: boolean, onChange: () => Promise<void>, eventsEnabled = true): AudioMoves {
  const [moves, setMoves] = useState<AudioMove[] | null>(null);
  const [unanswered, setUnanswered] = useState(false);
  const [starting, setStarting] = useState(false);
  const [cancelling, setCancelling] = useState<number[]>([]);
  const [refused, setRefused] = useState<AudioMoves['refused']>([]);
  const [failed, setFailed] = useState<Refusal | null>(null);
  // Only the answer to the newest question counts.
  const asked = useRef(0);
  // The moves that are not under way, to tell when that changes.
  const settled = useRef<string | null>(null);
  const { connected, resyncTick } = useAdminEvents(eventsEnabled);

  const applyMoves = useCallback(
    (list: AudioMove[]) => {
      if (!enabled) return;
      const now = list.filter((m) => !isActive(m)).map((m) => `${m.id}:${m.state}`).join();
      const changed = settled.current !== null && settled.current !== now;
      settled.current = now;
      setMoves(list);
      setUnanswered(false);
      if (changed) void onChange();
    },
    [enabled, onChange],
  );

  const reload = useCallback(async () => {
    if (!enabled) return;
    const mine = ++asked.current;
    try {
      const list = await adminApi.moves();
      if (mine !== asked.current) return;
      applyMoves(list);
    } catch {
      if (mine === asked.current) setUnanswered(true);
    }
  }, [enabled, applyMoves]);

  useEffect(() => {
    let over = false;
    queueMicrotask(() => {
      if (!over) void reload();
    });
    return () => {
      over = true;
    };
  }, [reload]);

  useEffect(() => {
    if (!enabled || !eventsEnabled) return;
    return onAdminMoves((list) => {
      // Advance sequence so an older in-flight REST response cannot overwrite newer SSE state.
      asked.current++;
      applyMoves(list);
    });
  }, [enabled, eventsEnabled, applyMoves]);

  const lastResync = useRef(resyncTick);
  useEffect(() => {
    if (resyncTick === lastResync.current) return;
    lastResync.current = resyncTick;
    if (eventsEnabled) void reload();
  }, [eventsEnabled, resyncTick, reload]);

  const visible = useVisible();
  const active = moves?.some(isActive) ?? false;
  // Counts the finished polls, failed ones too, so that each one arms the next.
  const [polls, setPolls] = useState(0);
  useEffect(() => {
    if (!eventsEnabled || !active || !visible || connected) return;
    const timer = setTimeout(() => void reload().finally(() => setPolls((n) => n + 1)), POLL_MS);
    return () => clearTimeout(timer);
  }, [eventsEnabled, active, visible, connected, polls, reload]);

  async function start(books: string[], to: string): Promise<AudioMoves['refused']> {
    setStarting(true);
    setFailed(null);
    setRefused([]);
    let out: AudioMoves['refused'];
    try {
      out = await adminApi.move(books, to);
    } catch (err) {
      out = [refusalOf(err)];
    }
    setRefused(out);
    await reload();
    setStarting(false);
    return out;
  }

  async function act(request: Promise<void>) {
    setFailed(null);
    try {
      await request;
    } catch (err) {
      // The move is in another state by now, which the list shows.
      if (!(err instanceof AdminError && err.code === 'move_state')) setFailed(refusalOf(err));
    }
    await reload();
  }

  return {
    enabled,
    moves,
    unanswered,
    starting,
    cancelling,
    refused,
    failed,
    start,
    resume: (id) => act(adminApi.continueMove(id)),
    cancel: async (id) => {
      setCancelling((was) => [...was, id]);
      await act(adminApi.cancelMove(id));
      setCancelling((was) => was.filter((x) => x !== id));
    },
    reload,
  };
}

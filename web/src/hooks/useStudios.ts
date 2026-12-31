import { useCallback, useEffect, useRef, useState } from 'react';
import { adminApi, type AdminStudios, type CodeState } from '../api/admin';
import { ApiError } from '../api/books';
import { onAdminTopic, useAdminEvents } from '../lib/adminEvents';
import { useVisible } from './useVisible';

const POLL_MS = 3000;
const TICK_MS = 1000;

export type StudiosState = { status: 'loading' } | { status: 'forbidden' } | { status: 'error' } | { status: 'ready'; data: AdminStudios };

interface Shown {
  code: string;
  id: string;
  /** By this device's clock, so that the server's need not agree with it. */
  deadline: number;
}

/** The code this page created, and what became of it. */
export interface PairingCode {
  code: string;
  /** `gone`: Hosting no longer knows the code, as after a restart. */
  state: Exclude<CodeState, 'none'> | 'replaced' | 'gone';
  secondsLeft: number;
}

/** The connected Studios and the Pairing Code of the Admin page. */
export function useStudios() {
  const [state, setState] = useState<StudiosState>({ status: 'loading' });
  const [shown, setShown] = useState<Shown | null>(null);
  const [now, setNow] = useState(() => Date.now());
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);

  // Answers are taken in the order they were asked for, and none asked before a code was made counts after it.
  const asked = useRef(0);
  const taken = useRef(0);
  const active = state.status !== 'forbidden';
  const { connected, resyncTick } = useAdminEvents(active);
  const visible = useVisible();

  const load = useCallback(async () => {
    const mine = ++asked.current;
    try {
      const data = await adminApi.studios();
      if (mine <= taken.current) return;
      taken.current = mine;
      setState({ status: 'ready', data });
    } catch (err) {
      if (mine <= taken.current) return;
      const refused = err instanceof ApiError && (err.status === 401 || err.status === 403);
      // A list already on screen stays when asking again fails.
      setState((was) => (refused ? { status: 'forbidden' } : was.status === 'ready' ? was : { status: 'error' }));
    }
  }, []);

  useEffect(() => {
    let over = false;
    queueMicrotask(() => {
      if (!over) void load();
    });
    return () => {
      over = true;
    };
  }, [load]);

  useEffect(() => {
    if (!active) return;
    return onAdminTopic('studios', () => void load());
  }, [active, load]);

  const lastResync = useRef(resyncTick);
  useEffect(() => {
    if (resyncTick === lastResync.current) return;
    lastResync.current = resyncTick;
    if (active) void load();
  }, [active, resyncTick, load]);

  const server = state.status === 'ready' ? state.data.code : null;
  let code: PairingCode | null = null;
  if (shown) {
    const secondsLeft = Math.max(0, Math.ceil((shown.deadline - now) / 1000));
    let became: PairingCode['state'] = 'active';
    if (server && server.id !== shown.id) became = server.state === 'none' ? 'gone' : 'replaced';
    else if (server && server.state !== 'active' && server.state !== 'none') became = server.state;
    else if (secondsLeft === 0) became = 'expired';
    code = { code: shown.code, state: became, secondsLeft };
  }

  const waiting = code?.state === 'active';
  useEffect(() => {
    if (!waiting) return;
    const tick = setInterval(() => setNow(Date.now()), TICK_MS);
    return () => clearInterval(tick);
  }, [waiting]);

  useEffect(() => {
    if (!active || !waiting || connected || !visible) return;
    const poll = setInterval(() => void load(), POLL_MS);
    return () => clearInterval(poll);
  }, [active, waiting, connected, visible, load]);

  async function act(action: () => Promise<void>) {
    setBusy(true);
    setFailed(false);
    try {
      await action();
      await load();
      return true;
    } catch {
      setFailed(true);
      await load();
      return false;
    } finally {
      setBusy(false);
    }
  }

  return {
    state,
    code,
    busy,
    failed,
    create: () =>
      act(async () => {
        const made = await adminApi.createCode();
        taken.current = asked.current;
        setState((was) =>
          was.status === 'ready' ? { ...was, data: { ...was.data, code: { id: made.id, state: 'active', secondsLeft: made.secondsLeft } } } : was,
        );
        setNow(Date.now());
        setShown({ code: made.code, id: made.id, deadline: Date.now() + made.secondsLeft * 1000 });
      }),
    revoke: (id: string) => act(() => adminApi.revoke(id)),
  };
}

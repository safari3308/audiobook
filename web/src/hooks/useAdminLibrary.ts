import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { adminApi, type AdminBook, type AdminStorage } from '../api/admin';
import { ApiError } from '../api/books';

const POLL_MS = 15_000;

// What waits for a Storage that is off or gone does not change from one moment to the next.
const beingFreed = (s: AdminStorage) => s.freeingBytes > 0 && s.reachable;

function onVisibility(changed: () => void) {
  document.addEventListener('visibilitychange', changed);
  return () => document.removeEventListener('visibilitychange', changed);
}
const isVisible = () => document.visibilityState !== 'hidden';

export interface AdminLibrary {
  /** Null until Hosting answered. */
  storages: AdminStorage[] | null;
  books: AdminBook[] | null;
  /** The newest question to Hosting went unanswered. */
  unanswered: boolean;
  busy: boolean;
  /** An unpublish did not work. */
  failed: boolean;
  unpublish: (id: string) => Promise<boolean>;
  /** Asks for everything again. */
  retry: () => void;
}

/**
 * The Storages and published Books of the Admin page. While files are being deleted and the page is visible, it
 * polls what is left, which costs no storage request, and lists the Storages again once that is done.
 */
export function useAdminLibrary(): AdminLibrary {
  const [storages, setStorages] = useState<AdminStorage[] | null>(null);
  const [books, setBooks] = useState<AdminBook[] | null>(null);
  const [unanswered, setUnanswered] = useState(false);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);

  // Only the answer to the newest question counts: one asked before an unpublish still lists the Book.
  const asked = useRef(0);

  const load = useCallback(async () => {
    const mine = ++asked.current;
    let missed = false;
    const take = async <T>(question: Promise<T>, set: (value: T) => void) => {
      try {
        const value = await question;
        if (mine === asked.current) set(value);
      } catch {
        missed = true;
      }
    };
    // Apart, because a Storage that is off keeps its answer waiting for seconds.
    await Promise.all([take(adminApi.books(), setBooks), take(adminApi.storages(), setStorages)]);
    if (mine === asked.current) setUnanswered(missed);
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

  // What waits for a Storage that is off or gone does not change from one moment to the next.
  const freeing = storages?.some(beingFreed) ?? false;
  const visible = useSyncExternalStore(onVisibility, isVisible);
  // Counts the finished polls, failed ones too, so that each one arms the next.
  const [polls, setPolls] = useState(0);
  useEffect(() => {
    if (!freeing || !visible) return;
    async function poll() {
      const mine = asked.current;
      try {
        const left = await adminApi.freeing();
        // A newer load knows better.
        if (mine !== asked.current) return;
        const next = storages?.map((s) => ({ ...s, freeingBytes: left[s.name] ?? 0 })) ?? null;
        setUnanswered(false);
        if (next?.some(beingFreed)) setStorages(next);
        // The used space has changed too: the one moment to list the Storages again.
        else await load();
      } catch {
        if (mine === asked.current) setUnanswered(true);
      }
    }
    const timer = setTimeout(() => void poll().finally(() => setPolls((n) => n + 1)), POLL_MS);
    return () => clearTimeout(timer);
  }, [freeing, visible, polls, storages, load]);

  async function unpublish(id: string) {
    setBusy(true);
    setFailed(false);
    let done = true;
    try {
      await adminApi.unpublish(id);
    } catch (err) {
      // Not found: someone else unpublished it meanwhile.
      done = err instanceof ApiError && err.status === 404;
      setFailed(!done);
    }
    if (done) setBooks((was) => was?.filter((b) => b.id !== id) ?? null);
    setBusy(false);
    void load();
    return done;
  }

  return { storages, books, unanswered, busy, failed, unpublish, retry: () => void load() };
}

import { useCallback, useEffect, useRef, useState } from 'react';
import { adminApi, type AdminBook, type AdminStorage } from '../api/admin';
import { ApiError } from '../api/books';

const POLL_MS = 5000;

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
}

/** The Storages and published Books of the Admin page. It asks again while files are being deleted. */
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
  const freeing = storages?.some((s) => s.freeingBytes > 0 && s.reachable) ?? false;
  useEffect(() => {
    if (!freeing) return;
    const poll = setTimeout(() => void load(), POLL_MS);
    return () => clearTimeout(poll);
  }, [freeing, storages, load]);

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

  return { storages, books, unanswered, busy, failed, unpublish };
}

import { useCallback, useEffect, useRef, useState } from 'react';
import { adminApi, type AdminBook, type AdminStorage, type StorageSettingsStatus } from '../api/admin';
import { ApiError } from '../api/books';
import { onAdminFreeing, onAdminTopic, useAdminEvents } from '../lib/adminEvents';
import { isLibraryNotReadyCode } from '../lib/storageSettings';
import { useVisible } from './useVisible';

const POLL_MS = 15_000;

// What waits for a Storage that is off or gone does not change from one moment to the next.
const beingFreed = (s: AdminStorage) => s.freeingBytes > 0 && s.reachable;


export interface AdminLibrary {
  /** Null until Hosting answered. */
  storages: AdminStorage[] | null;
  /** Storage lifecycle status reported alongside storages (absent in legacy mocks). */
  status: StorageSettingsStatus | null;
  books: AdminBook[] | null;
  /** The newest question to Hosting went unanswered. */
  unanswered: boolean;
  busy: boolean;
  /** Why an unpublish did not work: the audio of the Book is being moved, or anything else. */
  failed: 'moving' | 'other' | null;
  unpublish: (id: string) => Promise<boolean>;
  /** Asks for everything again. It keeps its identity. */
  retry: () => Promise<void>;
}

/**
 * The Storages and published Books of the Admin page. While files are being deleted and the page is visible, it
 * polls what is left, which costs no storage request, and lists the Storages again once that is done.
 */
export function useAdminLibrary(eventsEnabled = true): AdminLibrary {
  const [storages, setStorages] = useState<AdminStorage[] | null>(null);
  const [status, setStatus] = useState<StorageSettingsStatus | null>(null);
  const [books, setBooks] = useState<AdminBook[] | null>(null);
  const [unanswered, setUnanswered] = useState(false);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState<AdminLibrary['failed']>(null);

  // Only the answer to the newest question counts: one asked before an unpublish still lists the Book.
  const asked = useRef(0);
  const storagesRef = useRef<AdminStorage[] | null>(null);
  // Capture the newest SSE freeing snapshot arriving while a load() is in flight so slow REST responses
  // cannot drop completion events or overwrite newer freeing counts backwards.
  const loadInFlight = useRef(false);
  const freeingDuringLoad = useRef<Record<string, number> | null>(null);
  const { connected, resyncTick } = useAdminEvents(eventsEnabled);

  useEffect(() => {
    storagesRef.current = storages;
  }, [storages]);

  const load = useCallback(async () => {
    const mine = ++asked.current;
    loadInFlight.current = true;
    freeingDuringLoad.current = null;
    let missed = false;
    let needsFollowUp = false;
    const loadBooks = async () => {
      try {
        const value = await adminApi.books();
        if (mine === asked.current) setBooks(value);
      } catch (err) {
        if (err instanceof ApiError && isLibraryNotReadyCode(err.code)) {
          if (mine === asked.current) setBooks(null);
          return;
        }
        missed = true;
      }
    };
    const loadStorages = async () => {
      try {
        const res = await adminApi.storagesWithStatus();
        if (mine !== asked.current) return;
        const overlaid = freeingDuringLoad.current;
        freeingDuringLoad.current = null;
        let nextStorages = res.storages;
        if (overlaid !== null) {
          const wasFreeing = nextStorages.some(beingFreed);
          nextStorages = nextStorages.map((s) => ({ ...s, freeingBytes: overlaid[s.name] ?? 0 }));
          if (wasFreeing && !nextStorages.some(beingFreed)) needsFollowUp = true;
        }
        storagesRef.current = nextStorages;
        setStorages(nextStorages);
        setStatus(res.status ?? null);
      } catch {
        missed = true;
      }
    };
    // Apart, because a Storage that is off keeps its answer waiting for seconds.
    await Promise.all([loadBooks(), loadStorages()]);
    if (mine === asked.current) {
      loadInFlight.current = false;
      setUnanswered(missed);
      if (needsFollowUp) void load();
    }
  }, []);

  const applyFreeing = useCallback(
    (left: Record<string, number>) => {
      if (loadInFlight.current) freeingDuringLoad.current = left;
      const prev = storagesRef.current;
      if (!prev) return;
      const wasFreeing = prev.some(beingFreed);
      const next = prev.map((s) => ({ ...s, freeingBytes: left[s.name] ?? 0 }));
      storagesRef.current = next;
      setStorages(next);
      setUnanswered(false);
      // The used space has changed too: reload Storages and Books when freeing completes.
      if (wasFreeing && !next.some(beingFreed)) void load();
    },
    [load],
  );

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
    if (!eventsEnabled) return;
    const offBooks = onAdminTopic('books', () => void load());
    const offStorages = onAdminTopic('storages', () => void load());
    const offFreeing = onAdminFreeing(applyFreeing);
    return () => {
      offBooks();
      offStorages();
      offFreeing();
    };
  }, [eventsEnabled, load, applyFreeing]);

  const lastResync = useRef(resyncTick);
  useEffect(() => {
    if (resyncTick === lastResync.current) return;
    lastResync.current = resyncTick;
    if (eventsEnabled) void load();
  }, [eventsEnabled, resyncTick, load]);

  // What waits for a Storage that is off or gone does not change from one moment to the next.
  const freeing = storages?.some(beingFreed) ?? false;
  const visible = useVisible();
  // Counts the finished polls, failed ones too, so that each one arms the next.
  const [polls, setPolls] = useState(0);
  useEffect(() => {
    if (!eventsEnabled || !freeing || !visible || connected) return;
    async function poll() {
      const mine = asked.current;
      try {
        const left = await adminApi.freeing();
        // A newer load knows better.
        if (mine !== asked.current) return;
        const next = storages?.map((s) => ({ ...s, freeingBytes: left[s.name] ?? 0 })) ?? null;
        setUnanswered(false);
        if (next?.some(beingFreed)) {
          storagesRef.current = next;
          setStorages(next);
        }
        // The used space has changed too: the one moment to list the Storages again.
        else await load();
      } catch {
        if (mine === asked.current) setUnanswered(true);
      }
    }
    const timer = setTimeout(() => void poll().finally(() => setPolls((n) => n + 1)), POLL_MS);
    return () => clearTimeout(timer);
  }, [eventsEnabled, freeing, visible, connected, polls, storages, load]);

  async function unpublish(id: string) {
    setBusy(true);
    setFailed(null);
    let done = true;
    try {
      await adminApi.unpublish(id);
    } catch (err) {
      // Not found: someone else unpublished it meanwhile.
      done = err instanceof ApiError && err.status === 404;
      if (!done) setFailed(err instanceof ApiError && err.code === 'audio_moving' ? 'moving' : 'other');
    }
    if (done) setBooks((was) => was?.filter((b) => b.id !== id) ?? null);
    setBusy(false);
    void load();
    return done;
  }

  return { storages, status, books, unanswered, busy, failed, unpublish, retry: load };
}

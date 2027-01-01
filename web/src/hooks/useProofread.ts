import { useCallback, useEffect, useRef, useState } from 'react';
import { ApiError } from '../api/books';
import type { ConsoleEntry } from '../api/console';
import { proofreadApi } from '../api/proofread';
import type { SpellIssue } from '../api/spellcheck';
import { withoutDictWord } from '../lib/spellcheck';

export interface ProofreadBatchProgress {
  current: number;
  total: number;
  cachedParagraphs: number;
  newIssues: number;
  totalIssues: number;
}

export interface UseProofreadOptions {
  bookId: string;
  chapterId: string;
  events: readonly ConsoleEntry[];
  /** Current Studio server run ID; resetting when it changes prevents ignoring post-restart seq numbers. */
  run?: string;
  /** Optional flush callback run before starting proofread so the backend reads saved Chapter text. */
  beforeStart?: () => Promise<boolean>;
  /** Message shown when `beforeStart` returns false. */
  beforeStartError?: string;
}

function latestBatchFromEvents(
  events: readonly ConsoleEntry[],
  bookId: string,
  chapterId: string
): ProofreadBatchProgress | null {
  for (let i = events.length - 1; i >= 0; i--) {
    const e = events[i];
    if (e.bookId !== bookId || e.chapterId !== chapterId) continue;
    if (e.kind === 'proofread-done' || e.kind === 'proofread-cancelled' || e.kind === 'proofread-failed' || e.kind === 'proofread-started') {
      return null;
    }
    if (e.kind === 'proofread-batch') {
      return {
        current: e.chunk ?? 0,
        total: e.chunks ?? 0,
        cachedParagraphs: e.skipped ?? 0,
        newIssues: e.count ?? 0,
        totalIssues: e.total ?? 0,
      };
    }
  }
  return null;
}

/**
 * Manages Context Proofread (Spec 047) for the active Chapter:
 * cache hydration on open, SSE progress tracking, cancellation, dismiss,
 * force re-check, and unconfigured-LLM guidance.
 */
export function useProofread({
  bookId,
  chapterId,
  events,
  run = '',
  beforeStart,
  beforeStartError = 'Not saved yet, so nothing was done. Try again once the text is saved.',
}: UseProofreadOptions) {
  const [configured, setConfigured] = useState<boolean | null>(null);
  const [model, setModel] = useState('');
  const [issues, setIssues] = useState<SpellIssue[]>([]);
  const [running, setRunning] = useState(false);
  const [loading, setLoading] = useState(false);
  const [batch, setBatch] = useState<ProofreadBatchProgress | null>(null);
  const [error, setError] = useState('');
  const [unconfiguredHint, setUnconfiguredHint] = useState(false);
  const [force, setForce] = useState(false);

  const mounted = useRef(true);
  const activeKey = `${bookId}\0${chapterId}`;
  const activeKeyRef = useRef(activeKey);
  const lastSeqRef = useRef(0);
  const lastRunRef = useRef(run);
  const eventsRef = useRef(events);
  const runRef = useRef(run);

  useEffect(() => {
    eventsRef.current = events;
    runRef.current = run;
  }, [events, run]);

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  const refresh = useCallback(
    async (signal?: AbortSignal, opts?: { syncRunning?: boolean }): Promise<SpellIssue[]> => {
      if (!bookId || !chapterId) return [];
      const key = `${bookId}\0${chapterId}`;
      const syncRunning = opts?.syncRunning ?? true;
      try {
        const res = await proofreadApi.getCached(bookId, chapterId, signal);
        if (!mounted.current || signal?.aborted || activeKeyRef.current !== key) return [];
        const loaded = res.issues ?? [];
        setConfigured(res.configured);
        setModel(res.model);
        if (syncRunning) setRunning(res.running);
        setIssues(loaded);
        if (res.configured) setUnconfiguredHint(false);
        return loaded;
      } catch (err) {
        if (err instanceof DOMException && err.name === 'AbortError') return [];
        return [];
      }
    },
    [bookId, chapterId]
  );

  // Hydrate cache whenever the active Chapter changes.
  useEffect(() => {
    activeKeyRef.current = activeKey;
    lastRunRef.current = runRef.current;
    lastSeqRef.current = eventsRef.current.at(-1)?.seq ?? 0;
    setIssues([]);
    setRunning(false);
    setBatch(null);
    setError('');
    setUnconfiguredHint(false);
    if (!bookId || !chapterId) {
      setLoading(false);
      return;
    }
    const ctrl = new AbortController();
    setLoading(true);
    void proofreadApi
      .getCached(bookId, chapterId, ctrl.signal)
      .then((res) => {
        if (!mounted.current || ctrl.signal.aborted || activeKeyRef.current !== activeKey) return;
        setConfigured(res.configured);
        setModel(res.model);
        setRunning(res.running);
        setIssues(res.issues ?? []);
        if (res.running) {
          setBatch(latestBatchFromEvents(eventsRef.current, bookId, chapterId));
        }
      })
      .catch(() => {
        // Leave cache empty on transient hydration error; offline Spell Check continues unaffected.
      })
      .finally(() => {
        if (mounted.current && !ctrl.signal.aborted && activeKeyRef.current === activeKey) {
          setLoading(false);
        }
      });
    return () => ctrl.abort();
  }, [activeKey, bookId, chapterId]);

  // Process newly arrived SSE events for this Chapter.
  useEffect(() => {
    if (!bookId || !chapterId) return;
    if (run !== lastRunRef.current) {
      lastRunRef.current = run;
      lastSeqRef.current = 0;
    } else if (events.length === 0) {
      lastSeqRef.current = 0;
    }
    let shouldRefresh = false;
    let syncRunningOnRefresh = true;
    let maxSeq = lastSeqRef.current;

    for (const e of events) {
      if (e.seq <= lastSeqRef.current) continue;
      if (e.seq > maxSeq) maxSeq = e.seq;
      if (e.bookId !== bookId || e.chapterId !== chapterId) continue;
      if (e.source !== 'text') continue;

      switch (e.kind) {
        case 'proofread-started':
          setRunning(true);
          setError('');
          setBatch(null);
          if (e.name) setModel(e.name);
          break;
        case 'proofread-batch':
          setRunning(true);
          setBatch({
            current: e.chunk ?? 0,
            total: e.chunks ?? 0,
            cachedParagraphs: e.skipped ?? 0,
            newIssues: e.count ?? 0,
            totalIssues: e.total ?? 0,
          });
          shouldRefresh = true;
          syncRunningOnRefresh = false;
          break;
        case 'proofread-done':
          setRunning(false);
          setBatch(null);
          shouldRefresh = true;
          syncRunningOnRefresh = true;
          break;
        case 'proofread-cancelled':
          setRunning(false);
          setBatch(null);
          shouldRefresh = true;
          syncRunningOnRefresh = true;
          break;
        case 'proofread-failed':
          setRunning(false);
          setBatch(null);
          setError(e.error || 'Context proofread failed.');
          break;
        default:
          break;
      }
    }

    lastSeqRef.current = maxSeq;
    if (shouldRefresh) void refresh(undefined, { syncRunning: syncRunningOnRefresh });
  }, [events, run, bookId, chapterId, refresh]);

  const start = useCallback(
    async (opts?: { force?: boolean }): Promise<boolean> => {
      if (!bookId || !chapterId) return false;
      if (configured === false) {
        setUnconfiguredHint(true);
        setError('');
        return false;
      }
      setError('');
      setUnconfiguredHint(false);
      if (beforeStart && !(await beforeStart())) {
        if (mounted.current && activeKeyRef.current === `${bookId}\0${chapterId}`) {
          setError(beforeStartError);
        }
        return false;
      }
      const useForce = opts?.force ?? force;
      try {
        const res = await proofreadApi.start(bookId, chapterId, { force: useForce });
        if (!mounted.current || activeKeyRef.current !== `${bookId}\0${chapterId}`) return false;
        setConfigured(true);
        if (res.model) setModel(res.model);
        setRunning(true);
        setBatch(null);
        return true;
      } catch (err) {
        if (!mounted.current) return false;
        if (err instanceof ApiError && err.code === 'llm_not_configured') {
          setConfigured(false);
          setUnconfiguredHint(true);
          return false;
        }
        if (err instanceof ApiError && err.status === 409) {
          setRunning(true);
          return false;
        }
        setError(err instanceof Error ? err.message : String(err));
        return false;
      }
    },
    [bookId, chapterId, configured, force, beforeStart, beforeStartError]
  );

  const cancel = useCallback(async (): Promise<void> => {
    if (!bookId || !chapterId) return;
    setError('');
    try {
      await proofreadApi.cancel(bookId, chapterId);
      if (!mounted.current || activeKeyRef.current !== `${bookId}\0${chapterId}`) return;
      setRunning(false);
      setBatch(null);
    } catch (err) {
      if (mounted.current) setError(err instanceof Error ? err.message : String(err));
    }
  }, [bookId, chapterId]);

  const dismiss = useCallback(
    async (issue: SpellIssue): Promise<boolean> => {
      if (!bookId || !chapterId) return false;
      setError('');
      try {
        await proofreadApi.dismiss(bookId, chapterId, issue.id);
        if (!mounted.current || activeKeyRef.current !== `${bookId}\0${chapterId}`) return true;
        setIssues((prev) => prev.filter((item) => item.id !== issue.id));
        return true;
      } catch (err) {
        if (mounted.current) setError(err instanceof Error ? err.message : String(err));
        return false;
      }
    },
    [bookId, chapterId]
  );

  const applyAcceptedIssue = useCallback((accepted: SpellIssue, replacement: string) => {
    const delta = replacement.length - accepted.original.length;
    setIssues((prev) =>
      prev.flatMap((item) => {
        if (item.id === accepted.id) return [];
        if (item.paragraphIndex !== accepted.paragraphIndex) return [item];
        // Drop overlapping spans inside the same paragraph since their text changed.
        if (item.start < accepted.end && item.end > accepted.start) return [];
        if (delta !== 0 && item.start >= accepted.end) {
          return [{ ...item, start: item.start + delta, end: item.end + delta }];
        }
        return [item];
      })
    );
  }, []);

  const removeIssueById = useCallback((id: string) => {
    setIssues((prev) => prev.filter((item) => item.id !== id));
  }, []);

  const removeDictWord = useCallback((word: string) => {
    setIssues((prev) => withoutDictWord(prev, word));
  }, []);

  const clearHint = useCallback(() => setUnconfiguredHint(false), []);

  return {
    configured,
    model,
    issues,
    running,
    loading,
    batch,
    error,
    unconfiguredHint,
    force,
    setForce,
    clearHint,
    refresh,
    start,
    cancel,
    dismiss,
    applyAcceptedIssue,
    removeIssueById,
    removeDictWord,
  };
}

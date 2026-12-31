import { useSyncExternalStore } from 'react';
import type { AudioMove } from '../api/admin';

export type AdminTopic = 'books' | 'storages' | 'studios';

/** Shared state of Hosting's Admin SSE stream (`GET /api/admin/events`, spec 041). */
export interface AdminEventsState {
  connected: boolean;
  /** Incremented on SSE reconnect after a disconnect or when the tab returns to visible. */
  resyncTick: number;
}

const STREAM_URL = '/api/admin/events';
const READY_STATE_CLOSED = 2;
const RETRY_BASE_MS = 5_000;
const RETRY_MAX_MS = 30_000;

const empty: AdminEventsState = {
  connected: false,
  resyncTick: 0,
};

let state: AdminEventsState = empty;
let source: EventSource | null = null;
let retryTimer: ReturnType<typeof setTimeout> | null = null;
let retryDelay = RETRY_BASE_MS;
let needsResync = false;
let wasHidden = false;
let listeningBrowser = false;

const listeners = new Set<() => void>();
const movesListeners = new Set<(moves: AudioMove[]) => void>();
const freeingListeners = new Set<(freeing: Record<string, number>) => void>();
const topicListeners: Record<AdminTopic, Set<() => void>> = {
  books: new Set(),
  storages: new Set(),
  studios: new Set(),
};

const isVisible = () => typeof document === 'undefined' || document.visibilityState !== 'hidden';

function set(next: AdminEventsState) {
  state = next;
  listeners.forEach((l) => l());
}

function parse(message: MessageEvent<string>): unknown {
  try {
    return JSON.parse(message.data);
  } catch {
    return null; // ignore malformed events
  }
}

function onMoves(message: MessageEvent<string>) {
  const payload = parse(message);
  if (!payload || typeof payload !== 'object' || !Array.isArray((payload as { moves?: unknown }).moves)) return;
  const moves = (payload as { moves: AudioMove[] }).moves;
  movesListeners.forEach((cb) => cb(moves));
}

function onFreeing(message: MessageEvent<string>) {
  const payload = parse(message);
  if (!payload || typeof payload !== 'object') return;
  const raw = (payload as { freeing?: unknown }).freeing;
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return;
  const freeing: Record<string, number> = {};
  for (const [key, value] of Object.entries(raw)) {
    if (typeof value !== 'number' || !Number.isFinite(value)) return;
    freeing[key] = value;
  }
  freeingListeners.forEach((cb) => cb(freeing));
}

function onTopic(topic: AdminTopic) {
  return () => {
    topicListeners[topic].forEach((cb) => cb());
  };
}

function cancelRetry() {
  if (retryTimer === null) return;
  clearTimeout(retryTimer);
  retryTimer = null;
}

function scheduleRetry() {
  if (retryTimer !== null || listeners.size === 0 || !isVisible()) return;
  const delay = retryDelay;
  retryDelay = Math.min(retryDelay * 2, RETRY_MAX_MS);
  retryTimer = setTimeout(() => {
    retryTimer = null;
    if (listeners.size > 0 && isVisible()) open();
  }, delay);
}

function closeSource() {
  if (!source) return;
  source.close();
  source = null;
}

function open() {
  if (typeof EventSource === 'undefined' || source || !isVisible()) return;
  cancelRetry();
  const es = new EventSource(STREAM_URL);
  source = es;
  es.onopen = () => {
    if (source !== es) return;
    cancelRetry();
    retryDelay = RETRY_BASE_MS;
    const resync = needsResync;
    needsResync = false;
    set({
      connected: true,
      resyncTick: resync ? state.resyncTick + 1 : state.resyncTick,
    });
  };
  es.onerror = () => {
    if (source !== es) return;
    needsResync = true;
    if (es.readyState === READY_STATE_CLOSED) {
      // Non-200 response (401/403/429/502/503/proxy block): back off exponentially instead of
      // tight-looping or permanently locking out recovery after a server restart.
      closeSource();
      scheduleRetry();
    }
    if (state.connected) set({ ...state, connected: false });
  };
  es.addEventListener('moves', onMoves as EventListener);
  es.addEventListener('freeing', onFreeing as EventListener);
  es.addEventListener('books', onTopic('books'));
  es.addEventListener('storages', onTopic('storages'));
  es.addEventListener('studios', onTopic('studios'));
}

function handleVisibilityChange() {
  if (listeners.size === 0) return;
  if (!isVisible()) {
    wasHidden = true;
    needsResync = false;
    cancelRetry();
    closeSource();
    if (state.connected) set({ ...state, connected: false });
    return;
  }
  if (wasHidden) {
    wasHidden = false;
    retryDelay = RETRY_BASE_MS;
    cancelRetry();
    set({ ...state, resyncTick: state.resyncTick + 1 });
  }
  open();
}

function handleOnline() {
  if (listeners.size === 0 || !isVisible() || source) return;
  retryDelay = RETRY_BASE_MS;
  cancelRetry();
  open();
}

function attachBrowserListeners() {
  if (listeningBrowser) return;
  if (typeof document !== 'undefined') document.addEventListener('visibilitychange', handleVisibilityChange);
  if (typeof window !== 'undefined') window.addEventListener('online', handleOnline);
  listeningBrowser = true;
}

function detachBrowserListeners() {
  if (!listeningBrowser) return;
  if (typeof document !== 'undefined') document.removeEventListener('visibilitychange', handleVisibilityChange);
  if (typeof window !== 'undefined') window.removeEventListener('online', handleOnline);
  listeningBrowser = false;
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  attachBrowserListeners();
  if (!isVisible()) {
    wasHidden = true;
  } else {
    open();
  }
  return () => {
    listeners.delete(listener);
    if (listeners.size === 0) {
      detachBrowserListeners();
      cancelRetry();
      closeSource();
      retryDelay = RETRY_BASE_MS;
      needsResync = false;
      wasHidden = false;
      state = empty;
    }
  };
}

const noopSubscribe = () => () => {};
const snapshot = () => state;
const emptySnapshot = () => empty;

/** Subscribes to Hosting's shared Admin SSE stream (closed when hidden, disabled, or unmounted). */
export function useAdminEvents(enabled = true): AdminEventsState {
  return useSyncExternalStore(enabled ? subscribe : noopSubscribe, enabled ? snapshot : emptySnapshot);
}

/** Subscribes to a REST-authoritative invalidation topic (`books`, `storages`, or `studios`). */
export function onAdminTopic(topic: AdminTopic, listener: () => void): () => void {
  topicListeners[topic].add(listener);
  return () => {
    topicListeners[topic].delete(listener);
  };
}

/** Subscribes to inline Move Audio snapshots from SSE. */
export function onAdminMoves(listener: (moves: AudioMove[]) => void): () => void {
  movesListeners.add(listener);
  return () => {
    movesListeners.delete(listener);
  };
}

/** Subscribes to inline freeing-bytes snapshots from SSE. */
export function onAdminFreeing(listener: (freeing: Record<string, number>) => void): () => void {
  freeingListeners.add(listener);
  return () => {
    freeingListeners.delete(listener);
  };
}

/** Resets all shared SSE state and listeners (for tests). */
export function resetAdminEvents(): void {
  detachBrowserListeners();
  cancelRetry();
  closeSource();
  listeners.clear();
  movesListeners.clear();
  freeingListeners.clear();
  topicListeners.books.clear();
  topicListeners.storages.clear();
  topicListeners.studios.clear();
  retryDelay = RETRY_BASE_MS;
  needsResync = false;
  wasHidden = false;
  state = empty;
}

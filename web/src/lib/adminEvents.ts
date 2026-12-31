import { useSyncExternalStore } from 'react';
import type { AudioMove } from '../api/admin';

export type AdminTopic = 'books' | 'storages' | 'studios';

/** Shared state of Hosting's Admin SSE stream (`GET /api/admin/events`, spec 041). */
export interface AdminEventsState {
  connected: boolean;
  /** Incremented on SSE reconnect after a disconnect or when the tab returns to visible. */
  resyncTick: number;
  /** Latest inline Move Audio snapshot received over SSE, if any. */
  moves: AudioMove[] | null;
  /** Latest inline freeing-bytes snapshot received over SSE, if any. */
  freeing: Record<string, number> | null;
}

const STREAM_URL = '/api/admin/events';
const READY_STATE_CLOSED = 2;

const empty: AdminEventsState = {
  connected: false,
  resyncTick: 0,
  moves: null,
  freeing: null,
};

let state: AdminEventsState = empty;
let source: EventSource | null = null;
let blocked = false;
let needsResync = false;
let wasHidden = false;
let listeningVisibility = false;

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
  set({ ...state, moves });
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
  set({ ...state, freeing });
  freeingListeners.forEach((cb) => cb(freeing));
}

function onTopic(topic: AdminTopic) {
  return () => {
    topicListeners[topic].forEach((cb) => cb());
  };
}

function closeSource() {
  if (!source) return;
  source.close();
  source = null;
}

function open() {
  if (typeof EventSource === 'undefined' || source || blocked || !isVisible()) return;
  const es = new EventSource(STREAM_URL);
  source = es;
  es.onopen = () => {
    if (source !== es) return;
    const resync = needsResync;
    needsResync = false;
    set({
      ...state,
      connected: true,
      resyncTick: resync ? state.resyncTick + 1 : state.resyncTick,
    });
  };
  es.onerror = () => {
    if (source !== es) return;
    if (es.readyState === READY_STATE_CLOSED) {
      // Non-stream response (401/403/429/503 or proxy block): stop retrying to avoid tight loops.
      // Polling fallback handles updates until visibility changes or the Admin shell remounts.
      closeSource();
      blocked = true;
      needsResync = false;
    } else {
      needsResync = true;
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
    closeSource();
    if (state.connected) set({ ...state, connected: false });
    return;
  }
  if (wasHidden) {
    wasHidden = false;
    blocked = false;
    set({ ...state, resyncTick: state.resyncTick + 1 });
  }
  open();
}

function attachVisibility() {
  if (listeningVisibility || typeof document === 'undefined') return;
  document.addEventListener('visibilitychange', handleVisibilityChange);
  listeningVisibility = true;
}

function detachVisibility() {
  if (!listeningVisibility || typeof document === 'undefined') return;
  document.removeEventListener('visibilitychange', handleVisibilityChange);
  listeningVisibility = false;
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  attachVisibility();
  if (!isVisible()) {
    wasHidden = true;
  } else {
    open();
  }
  return () => {
    listeners.delete(listener);
    if (listeners.size === 0) {
      detachVisibility();
      closeSource();
      blocked = false;
      needsResync = false;
      wasHidden = false;
      state = empty;
    }
  };
}

const snapshot = () => state;

/** Subscribes to Hosting's shared Admin SSE stream (closed when hidden or unmounted). */
export function useAdminEvents(): AdminEventsState {
  return useSyncExternalStore(subscribe, snapshot);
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
  detachVisibility();
  closeSource();
  listeners.clear();
  movesListeners.clear();
  freeingListeners.clear();
  topicListeners.books.clear();
  topicListeners.storages.clear();
  topicListeners.studios.clear();
  blocked = false;
  needsResync = false;
  wasHidden = false;
  state = empty;
}

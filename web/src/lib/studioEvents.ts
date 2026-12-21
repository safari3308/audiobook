import { useSyncExternalStore } from 'react';
import type { NarrationEvent } from '../api/narration';

/** The Narration Feed as the browser sees it, and whether the stream is currently open. */
export interface StudioEvents {
  events: NarrationEvent[];
  connected: boolean;
}

const KEEP = 200;
const empty: StudioEvents = { events: [], connected: false };

let state = empty;
let source: EventSource | null = null;
const listeners = new Set<() => void>();

function set(next: StudioEvents) {
  state = next;
  listeners.forEach((l) => l());
}

function onNarration(message: MessageEvent<string>) {
  let e: NarrationEvent;
  try {
    e = JSON.parse(message.data) as NarrationEvent;
  } catch {
    return; // ignore a malformed event
  }
  if (e.kind === 'cleared') {
    set({ ...state, events: [] });
    return;
  }
  const last = state.events.at(-1);
  // After a server restart the numbering starts again; drop what belongs to the old run.
  const base = last && e.seq <= last.seq ? state.events.filter((x) => x.seq < e.seq) : state.events;
  if (base.some((x) => x.seq === e.seq)) return;
  set({ ...state, events: [...base, e].slice(-KEEP) });
}

function open() {
  if (typeof EventSource === 'undefined') return; // callers fall back to polling
  source = new EventSource('/api/studio/events');
  source.onopen = () => set({ ...state, connected: true });
  source.onerror = () => set({ ...state, connected: false });
  source.addEventListener('narration', onNarration as EventListener);
}

/** One EventSource is shared by every component; it opens with the first subscriber and closes with the last. */
function subscribe(listener: () => void) {
  listeners.add(listener);
  if (!source) open();
  return () => {
    listeners.delete(listener);
    if (listeners.size === 0) {
      source?.close();
      source = null;
      state = empty;
    }
  };
}

const snapshot = () => state;

export function useStudioEvents(): StudioEvents {
  return useSyncExternalStore(subscribe, snapshot);
}

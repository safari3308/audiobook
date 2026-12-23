import { useSyncExternalStore } from 'react';
import type { ConsoleEntry } from '../api/console';
import { appendEntry } from './activity';

/** The Console as the browser sees it, the run of Studio it came from, and whether the stream is open. */
export interface StudioEvents {
  events: ConsoleEntry[];
  run: string;
  connected: boolean;
}

const empty: StudioEvents = { events: [], run: '', connected: false };

let state = empty;
let source: EventSource | null = null;
/** The newest number seen in this run, which stays when the list is emptied. */
let lastSeq = 0;
const listeners = new Set<() => void>();

function set(next: StudioEvents) {
  state = next;
  listeners.forEach((l) => l());
}

function parse<T>(message: MessageEvent<string>): T | null {
  try {
    return JSON.parse(message.data) as T;
  } catch {
    return null; // ignore a malformed event
  }
}

/** Every connection starts with the whole list, which replaces what the tab had: after a restart or a lost
 * connection nothing is missing and nothing shows twice. */
function onSnapshot(message: MessageEvent<string>) {
  const s = parse<{ run: string; entries: ConsoleEntry[] }>(message);
  if (!s || !Array.isArray(s.entries)) return;
  lastSeq = s.entries.at(-1)?.seq ?? 0;
  set({ ...state, run: s.run, events: s.entries });
}

function onEntry(message: MessageEvent<string>) {
  const e = parse<ConsoleEntry>(message);
  if (!e || !(e.seq > lastSeq)) return;
  lastSeq = e.seq;
  set({ ...state, events: e.kind === 'cleared' ? [] : appendEntry(state.events, e) });
}

function open() {
  if (typeof EventSource === 'undefined') return; // callers fall back to polling
  source = new EventSource('/api/studio/events');
  source.onopen = () => set({ ...state, connected: true });
  source.onerror = () => set({ ...state, connected: false });
  source.addEventListener('snapshot', onSnapshot as EventListener);
  source.addEventListener('entry', onEntry as EventListener);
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
      lastSeq = 0;
      state = empty;
    }
  };
}

const snapshot = () => state;

export function useStudioEvents(): StudioEvents {
  return useSyncExternalStore(subscribe, snapshot);
}

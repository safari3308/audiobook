import { useSyncExternalStore } from 'react';
import type { ConsoleEntry } from '../api/console';
import { appendEntry } from './activity';
import { checkSession, session } from './session';

/** The Console as the browser sees it, the run of Studio it came from, and whether the stream is open. */
export interface StudioEvents {
  events: ConsoleEntry[];
  /** The newest narration entry of each Book that Clear took away: a running job is still shown from it. */
  cleared: ConsoleEntry[];
  run: string;
  connected: boolean;
}

const empty: StudioEvents = { events: [], cleared: [], run: '', connected: false };

let state = empty;
let source: EventSource | null = null;
/** The newest number seen in this run, which stays when the list is emptied. */
let lastSeq = 0;
const listeners = new Set<() => void>();
/** Waiting to open the stream again. */
let again: number | undefined;
/** The pause before that. */
export const REOPEN = 2000;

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
  set({ ...state, run: s.run, events: s.entries, cleared: [] });
}

function onEntry(message: MessageEvent<string>) {
  const e = parse<ConsoleEntry>(message);
  if (!e || !(e.seq > lastSeq)) return;
  lastSeq = e.seq;
  if (e.kind === 'cleared') set({ ...state, events: [], cleared: newestNarration([...state.cleared, ...state.events]) });
  else set({ ...state, events: appendEntry(state.events, e) });
}

function newestNarration(entries: ConsoleEntry[]): ConsoleEntry[] {
  const byBook = new Map<string | undefined, ConsoleEntry>();
  for (const e of entries) if (e.source === 'narration') byBook.set(e.bookId, e);
  return [...byBook.values()];
}

function open() {
  if (typeof EventSource === 'undefined') return; // callers fall back to polling
  source = new EventSource('/api/studio/events');
  source.onopen = () => set({ ...state, connected: true });
  source.onerror = () => {
    set({ ...state, connected: false });
    // The browser tries again by itself after a lost connection, but not after an answer that is no stream: an
    // ended session, or the error page of a proxy. Only a Studio with sign-in has either.
    if (!session().signIn || source?.readyState !== 2 || again !== undefined) return;
    void checkSession();
    again = window.setTimeout(() => {
      again = undefined;
      source?.close();
      source = null;
      if (listeners.size > 0) open();
    }, REOPEN);
  };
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
      window.clearTimeout(again);
      again = undefined;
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

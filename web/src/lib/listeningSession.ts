import type { ChapterRef, ChapterText, PublishedManifest, TimedSentence } from '../api/library';
import type { Place, Progress } from '../api/progress';
import type { Offer } from '../hooks/useProgress';
import type { PlaybackFailure } from './audioFallback';
import { clearStopReason, resetPlaybackTimers } from '../hooks/usePlaybackTimers';
import { savesSettled, type Pending } from './progress';
import type { SleepTimer, StopReason } from './timers';

/** How long sign-out waits for the place to be saved. */
export const SIGN_OUT_WAIT_MS = 3000;

/** What travels with a navigation inside the player: keep playing, or go to a chosen place. */
export interface Arrival {
  place?: Place;
  play?: boolean;
  /** The session moved on by itself, so the Listener did not touch the app there. */
  auto?: boolean;
  /** The places the Listener was shown before choosing to come here. */
  shown?: Pending;
  /** `place` is a Bookmark's: after a republish its Sentence is found by the words. */
  bookmark?: boolean;
  /**
   * Open the Chapter at a Sentence, to look at it: unlike `place` it moves no audio and saves nothing, and the
   * saved place is still offered.
   */
  show?: { sentenceId: string; sentenceIndex: number };
}

export interface SessionRequest {
  manifest: PublishedManifest;
  chapter: ChapterRef;
  /** Null when the Listener did not come from the player. */
  arrived: Arrival | null;
}

/** The Listening Session: the one Chapter open for listening. */
export interface Session extends SessionRequest {
  /** Tells one session from the next, also for the same Chapter. */
  serial: number;
  /** Chapters the session has moved on from since the Listener opened one. */
  left: string[];
}

/** What the Listener can do with the session. The object stays the same for the whole session. */
export interface SessionActions {
  toggle: () => void;
  seekTo: (chapterTime: number) => void;
  skip: (delta: number) => void;
  setSpeed: (speed: number) => void;
  previous: () => void;
  next: () => void;
  seekToSentence: (sentenceId: string) => void;
  /** Continues from a saved place. */
  resume: (place: Place) => void;
  dismissOffer: () => void;
  /**
   * Call inside a tap that will replace this session. The shared element is made ready for the next audio unless
   * it is playing, and this session stays usable until then.
   */
  unlock: () => void;
  /** Takes one of the other device's places. */
  jumpThere: (place: Place) => void;
  keepMine: () => void;
  startSleep: (choice: number | 'chapter' | null) => void;
  /** Saves the place as something the Listener did, and ends the session. */
  close: () => void;
}

/** What the running session shows. */
export interface SessionView {
  bookId: string;
  chapterId: string;
  playing: boolean;
  loading: boolean;
  time: number;
  duration: number;
  speed: number;
  error: '' | 'play';
  failure: PlaybackFailure | null;
  textStatus: 'loading' | 'ready' | 'error';
  content: { text: ChapterText; sentences: TimedSentence[] } | null;
  textError: string;
  activeId: string | null;
  /** Playback stopped before a Chapter whose audio comes later. */
  endsHere: boolean;
  offer: Offer | null;
  conflict: Progress | null;
  sleep: SleepTimer;
  secondsLeft: number;
  stoppedBy: StopReason | null;
  actions: SessionActions;
}

export interface ListeningState {
  session: Session | null;
  view: SessionView | null;
  /** The listening page keeps the current Sentence in view. */
  following: boolean;
  /** Audio has been played, so the session goes along to other pages. */
  played: boolean;
}

const EMPTY: ListeningState = { session: null, view: null, following: true, played: false };
let state = EMPTY;
let serial = 0;
/** The pages that show the session; one never played ends when the last of them is left. */
const holders = new Set<object>();
/** Saves the running session's place; set by whoever runs it. */
let leaving: (() => void) | null = null;
const listeners = new Set<() => void>();

function set(patch: Partial<ListeningState>) {
  state = { ...state, ...patch };
  listeners.forEach((l) => l());
}

export const listeningState = () => state;

export function subscribeListening(listener: () => void): () => void {
  listeners.add(listener);
  return () => void listeners.delete(listener);
}

/**
 * Asks for a session on a Chapter. The Chapter that already is the session goes on; another one saves the
 * old place first. Returns the release, for when the page is left.
 */
export function openListening(request: SessionRequest): () => void {
  const holder = {};
  holders.add(holder);
  const now = state.session;
  if (!now || now.manifest.id !== request.manifest.id || now.chapter.id !== request.chapter.id) {
    leaving?.();
    leaving = null;
    clearStopReason();
    set({ ...EMPTY, session: { ...request, serial: ++serial, left: [] } });
  }
  return () => {
    holders.delete(holder);
    // The next page, or React mounting this one again, takes hold before this runs.
    queueMicrotask(() => {
      if (holders.size === 0 && !state.played) endListening();
    });
  };
}

/**
 * The session goes on to another Chapter of its Book by itself or by its own controls: it saves the old place,
 * and keeps going along to other pages if it did before.
 */
export function moveListening(of: number, chapter: ChapterRef, arrived: Arrival) {
  const now = state.session;
  if (now?.serial !== of) return;
  leaving?.();
  leaving = null;
  clearStopReason();
  const left = [...now.left, now.chapter.id].filter((id) => id !== chapter.id);
  set({ ...EMPTY, played: state.played, session: { manifest: now.manifest, chapter, arrived, serial: ++serial, left } });
}

/** The session's current Chapter, when the session has moved on from this one. */
export function movedOnFrom(bookId: string, chapterId: string): string | null {
  const now = state.session;
  return now?.manifest.id === bookId && now.left.includes(chapterId) ? now.chapter.id : null;
}

/** Saves the place and ends the session. */
export function endListening() {
  if (!state.session) return;
  leaving?.();
  leaving = null;
  set(EMPTY);
}

/** Ends the session and waits, not for long, until its place is saved. */
export async function endListeningForSignOut(): Promise<void> {
  endListening();
  resetPlaybackTimers();
  await savesSettled(SIGN_OUT_WAIT_MS);
}

/** The one who runs the session says how to save its place. Returns the undo. */
export function onLeaveListening(of: number, save: () => void): () => void {
  if (state.session?.serial !== of) return () => {};
  leaving = save;
  return () => {
    if (leaving === save) leaving = null;
  };
}

/** Shows what the session is doing. Readers hear of it only when a field has changed. */
export function publishListening(of: number, view: SessionView) {
  if (state.session?.serial !== of) return;
  const old = state.view;
  if (old && (Object.keys(view) as (keyof SessionView)[]).every((k) => Object.is(old[k], view[k]))) return;
  set({ view, played: state.played || view.playing });
}

export function setFollowing(following: boolean) {
  if (state.following !== following) set({ following });
}

/** Forgets the session without saving; for tests. */
export function resetListening() {
  holders.clear();
  leaving = null;
  set(EMPTY);
}

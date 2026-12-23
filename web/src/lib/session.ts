// The session of a Studio with sign-in (spec 029). Without sign-in nothing here does anything.
//
// The page is never replaced when a session ends: what was typed stays, the savers keep trying, and a notice
// offers to sign in again in another tab. This module only notices the end, and the return.
import { useSyncExternalStore } from 'react';
import { fetchMe } from '../api/auth';

export interface Session {
  /** Studio asks for sign-in. */
  signIn: boolean;
  /** The session ended while the page was open. */
  ended: boolean;
}

/** How often an ended session asks whether someone signed in again. */
export const SESSION_CHECK = 2000;
/** A question a proxy holds open is given up, so that the next one can be asked. */
export const CHECK_TIMEOUT = 10_000;

const off: Session = { signIn: false, ended: false };
let state = off;
let plainFetch: typeof fetch | null = null;
let timer: number | undefined;
// Counts the ends and returns of the session. An answer to a question asked before the latest one is old news.
let era = 0;
let pending: Promise<void> | null = null;
const listeners = new Set<() => void>();
const returnListeners = new Set<() => void>();

function set(next: Session) {
  state = next;
  listeners.forEach((l) => l());
}

export const session = () => state;

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => void listeners.delete(listener);
}

export const useSession = () => useSyncExternalStore(subscribe, session);

/** Called when someone signed in again after the session had ended. */
export function onSignedIn(listener: () => void) {
  returnListeners.add(listener);
  return () => void returnListeners.delete(listener);
}

function stopChecking() {
  window.clearInterval(timer);
  timer = undefined;
  window.removeEventListener('focus', askAgain);
}

/** Coming back from the tab that signed in should not wait for the timer, nor for a question still open. */
const askAgain = () => void checkSession(true);

function markEnded() {
  if (!state.signIn || state.ended) return;
  era++;
  set({ ...state, ended: true });
  timer = window.setInterval(() => void checkSession(), SESSION_CHECK);
  window.addEventListener('focus', askAgain);
}

async function ask() {
  const asked = era;
  const me = await fetchMe(AbortSignal.timeout(CHECK_TIMEOUT));
  if (asked !== era) return;
  if (me.status === 'signed-out') markEnded();
  if (me.status === 'signed-in' && state.ended) {
    era++;
    stopChecking();
    set({ ...state, ended: false });
    returnListeners.forEach((l) => l());
  }
}

/**
 * Asks the server who is signed in. No answer changes nothing. While a question is open no second one is asked,
 * unless a `fresh` answer is wanted.
 */
export function checkSession(fresh = false): Promise<void> {
  if (pending && !fresh) return pending;
  const question: Promise<void> = ask().finally(() => {
    if (pending === question) pending = null;
  });
  pending = question;
  return question;
}

const isAPI = (input: RequestInfo | URL) =>
  new URL(input instanceof Request ? input.url : String(input), window.location.href).pathname.startsWith('/api/');

/**
 * Starts to watch every answer of the API for "sign in required". It is done in one place, around fetch, so
 * that no request, also one added later, can miss the end of the session.
 */
export function watchSession() {
  if (state.signIn) return;
  set({ signIn: true, ended: false });
  const inner = window.fetch;
  plainFetch = inner;
  window.fetch = async (input, init) => {
    const asked = era;
    const res = await inner.call(window, input, init);
    if (res.status === 401 && isAPI(input)) {
      void res
        .clone()
        .json()
        .then((body: { code?: string }) => {
          if (body.code === 'signin_required' && asked === era) markEnded();
        })
        .catch(() => {}); // a 401 that is not ours says nothing about the session
    }
    return res;
  };
}

/** For tests: forget the session and give fetch back. */
export function resetSession() {
  stopChecking();
  if (plainFetch) window.fetch = plainFetch;
  plainFetch = null;
  state = off;
  era++;
  pending = null;
  returnListeners.clear();
}

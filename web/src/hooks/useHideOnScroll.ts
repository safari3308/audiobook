import { useCallback, useEffect, useRef, useState } from 'react';
import { afterScroll, shownAt, type HideState } from '../lib/hideOnScroll';
import { listeningState } from '../lib/listeningSession';

const OPEN = '[role="dialog"], [role="alertdialog"]';
/** What shows that a scroll is the Listener's own. */
const INPUT = ['wheel', 'touchstart', 'keydown', 'pointerdown'] as const;

/**
 * Whether scrolling has hidden the navigation. It shows again when another page opens, and on `show`.
 * `onSessionPage` says that the page shown is the one that may scroll by itself to follow the audio. While
 * `pinned`, scrolling changes nothing.
 */
export function useHideOnScroll(pathname: string, onSessionPage: boolean, pinned: boolean) {
  const [hidden, setHidden] = useState(false);
  const state = useRef<HideState>(shownAt(0));
  const follows = useRef(onSessionPage);
  const held = useRef(pinned);
  useEffect(() => {
    follows.current = onSessionPage;
    held.current = pinned;
  }, [onSessionPage, pinned]);

  const show = useCallback(() => {
    state.current = shownAt(Math.max(0, window.scrollY));
    setHidden(false);
  }, []);

  // Another page: shown, whatever the old one left behind.
  const [page, setPage] = useState(pathname);
  if (page !== pathname) {
    setPage(pathname);
    setHidden(false);
  }
  useEffect(() => {
    state.current = shownAt(Math.max(0, window.scrollY));
  }, [pathname]);

  useEffect(() => {
    // After Back or Forward the browser puts the old scroll position back, which is nobody scrolling.
    let restoring = false;
    const onHistory = () => {
      restoring = true;
    };
    const onInput = () => {
      restoring = false;
    };
    const onScroll = () => {
      if (restoring) {
        show();
        return;
      }
      const { following, view } = listeningState();
      state.current = afterScroll(state.current, {
        y: window.scrollY,
        max: document.documentElement.scrollHeight - window.innerHeight,
        following: follows.current && following && Boolean(view?.activeId),
        frozen: held.current || document.querySelector(OPEN) !== null,
      });
      setHidden(state.current.hidden);
    };
    window.addEventListener('scroll', onScroll, { passive: true });
    window.addEventListener('popstate', onHistory);
    for (const type of INPUT) window.addEventListener(type, onInput, { passive: true, capture: true });
    return () => {
      window.removeEventListener('scroll', onScroll);
      window.removeEventListener('popstate', onHistory);
      for (const type of INPUT) window.removeEventListener(type, onInput, { capture: true });
    };
  }, [show]);

  return { hidden, show };
}

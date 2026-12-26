import { useCallback, useEffect, useRef, useState } from 'react';
import { afterScroll, shownAt, type HideState } from '../lib/hideOnScroll';
import { listeningState } from '../lib/listeningSession';

const OPEN = '[role="dialog"], [role="alertdialog"]';

/**
 * Whether scrolling has hidden the navigation. It shows again when another page opens, and on `show`.
 * `onSessionPage` says that the page shown is the one that may scroll by itself to follow the audio.
 */
export function useHideOnScroll(pathname: string, onSessionPage: boolean) {
  const [hidden, setHidden] = useState(false);
  const state = useRef<HideState>(shownAt(0));
  const follows = useRef(onSessionPage);
  useEffect(() => {
    follows.current = onSessionPage;
  }, [onSessionPage]);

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
    const onScroll = () => {
      const { following, view } = listeningState();
      state.current = afterScroll(state.current, {
        y: window.scrollY,
        max: document.documentElement.scrollHeight - window.innerHeight,
        following: follows.current && following && Boolean(view?.activeId),
        frozen: document.querySelector(OPEN) !== null,
      });
      setHidden(state.current.hidden);
    };
    window.addEventListener('scroll', onScroll, { passive: true });
    return () => window.removeEventListener('scroll', onScroll);
  }, []);

  return { hidden, show };
}

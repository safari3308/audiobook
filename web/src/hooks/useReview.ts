import { useCallback, useEffect, useRef, type RefObject } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';

/**
 * Whether the Chapter review is shown on the Book page, and at which Chapter it starts. It has its own entry in the
 * browser history under the address of the page, so Back closes it, Forward and a reload show it again, and what
 * lies behind it stays as it is. Closing gives the focus back to what opened it, or to `fallback`.
 */
export function useReview(fallback: RefObject<HTMLElement | null>) {
  const navigate = useNavigate();
  const { pathname, search, state } = useLocation();
  const from = state as { review?: string } | null;
  const open = typeof from?.review === 'string';
  const opener = useRef<HTMLElement | null>(null);
  /** Set while a close is on its way, so a second Escape does not leave the page too. */
  const closing = useRef(false);
  const next = useRef<(() => void) | null>(null);

  const show = useCallback(
    (chapterId: string) => navigate(`${pathname}${search}`, { replace: open, state: { ...from, review: chapterId } }),
    [navigate, pathname, search, open, from]
  );
  /** Remembers what has the focus now; call it before anything else takes the focus. */
  const remember = useCallback(() => {
    if (!open) opener.current = document.activeElement as HTMLElement | null;
  }, [open]);
  /** Goes back to the page behind the review. `then` runs once that is on screen, and takes care of the focus. */
  const close = useCallback(
    (then?: () => void) => {
      if (!open || closing.current) return;
      closing.current = true;
      next.current = then ?? null;
      // A copied browser tab can start at the review: then there is nothing to go back to.
      if ((window.history.state as { idx?: number } | null)?.idx === 0) navigate(`${pathname}${search}`, { replace: true, state: null });
      else navigate(-1);
    },
    [open, navigate, pathname, search]
  );

  const was = useRef(open);
  useEffect(() => {
    if (was.current === open) return;
    was.current = open;
    closing.current = false;
    if (open) return;
    const then = next.current;
    next.current = null;
    if (then) then();
    else if (!document.activeElement || document.activeElement === document.body) {
      const back = opener.current;
      (back?.isConnected && back !== document.body ? back : fallback.current)?.focus();
    }
  }, [open, fallback]);

  return { open, chapterId: from?.review ?? '', show, remember, close };
}

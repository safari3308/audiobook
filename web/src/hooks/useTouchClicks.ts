import { useCallback } from 'react';

const CONTROL = 'button, a[href]';

/** Set on the root element while text is selected, by `useTextSelection`. */
export const textIsSelected = () => document.documentElement.dataset.selecting !== undefined;

/**
 * A ref for what stands over the Chapter text. Selected lines may lie under it, and iOS then takes a tap as one
 * on the selection, so no click follows. While text is selected, a touch on a button or link is cancelled and
 * turned into its click when the finger lifts, which still counts as the Listener's tap (audio may start). iOS
 * sometimes gives a `touchstart` that cannot be cancelled and then no click either; the `touchend` is cancelled
 * then. Without a selection, and for sliders and select boxes, the browser does what it always does.
 */
export function useTouchClicks() {
  // React listens to touchstart passively, which cannot cancel it.
  return useCallback((element: HTMLElement | null) => {
    if (!element) return;
    let touched: Element | null = null;
    /** The browser's own handling of this touch was cancelled at its start. */
    let taken = false;
    // WebKit may name a text node as the target of a touch.
    const control = (node: EventTarget | null) =>
      node instanceof Node ? ((node instanceof Element ? node : node.parentElement)?.closest(CONTROL) ?? null) : null;
    const start = (e: TouchEvent) => {
      touched = textIsSelected() ? control(e.target) : null;
      taken = touched !== null && e.cancelable;
      if (taken) e.preventDefault();
    };
    const end = (e: TouchEvent) => {
      const pressed = touched;
      touched = null;
      // Neither could be cancelled: the browser is scrolling.
      if (!pressed || (!taken && !e.cancelable)) return;
      if (e.cancelable) e.preventDefault();
      const finger = e.changedTouches[0];
      if (control(document.elementFromPoint(finger.clientX, finger.clientY)) === pressed) (pressed as HTMLElement).click();
    };
    const cancel = () => {
      touched = null;
    };
    element.addEventListener('touchstart', start, { passive: false });
    element.addEventListener('touchend', end, { passive: false });
    element.addEventListener('touchcancel', cancel);
    return () => {
      element.removeEventListener('touchstart', start);
      element.removeEventListener('touchend', end);
      element.removeEventListener('touchcancel', cancel);
    };
  }, []);
}

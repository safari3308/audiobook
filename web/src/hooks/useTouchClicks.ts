import { useCallback } from 'react';

const CONTROL = 'button, a[href]';

/** Set on the root element while text is selected, by `useTextSelection`. */
export const textIsSelected = () => document.documentElement.dataset.selecting !== undefined;

/**
 * A ref for what stands over the Chapter text. Selected lines may lie under it, and iOS then takes a tap as one
 * on the selection, so no click follows. While text is selected, a touch on a button or link is cancelled and
 * turned into its click when the finger lifts, which still counts as the Listener's tap (audio may start). Without
 * a selection, and for sliders and select boxes, the browser does what it always does.
 */
export function useTouchClicks() {
  // React listens to touchstart passively, which cannot cancel it.
  return useCallback((element: HTMLElement | null) => {
    if (!element) return;
    let touched: Element | null = null;
    // WebKit may name a text node as the target of a touch.
    const control = (node: EventTarget | null) =>
      node instanceof Node ? ((node instanceof Element ? node : node.parentElement)?.closest(CONTROL) ?? null) : null;
    const start = (e: TouchEvent) => {
      // One that cannot be cancelled gets its click from the browser.
      touched = textIsSelected() && e.cancelable ? control(e.target) : null;
      if (touched) e.preventDefault();
    };
    const end = (e: TouchEvent) => {
      const pressed = touched;
      touched = null;
      if (!pressed) return;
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

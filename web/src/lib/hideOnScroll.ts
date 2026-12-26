/** How far one has to scroll in one direction before the navigation hides or shows. */
export const SCROLL_DISTANCE = 24;

export interface HideState {
  hidden: boolean;
  /** Where the page was at the last scroll, within its ends. */
  last: number;
  /** Where the current run in one direction started. */
  anchor: number;
  direction: -1 | 0 | 1;
}

export interface Scroll {
  y: number;
  /** The furthest the page scrolls; 0 or less when it is too short to scroll. */
  max: number;
  /** The page scrolls by itself to follow the audio. */
  following: boolean;
  /** A sheet, the dictionary or a question is open. */
  frozen: boolean;
}

/** Shown, with the page at `y`. */
export function shownAt(y: number): HideState {
  return { hidden: false, last: y, anchor: y, direction: 0 };
}

export function afterScroll(state: HideState, { y, max, following, frozen }: Scroll): HideState {
  // The bounce at the ends of the page on iOS does not count.
  const at = Math.min(Math.max(y, 0), Math.max(max, 0));
  // Before `frozen`: nothing looks again when what is open closes, and the top must show.
  if (at === 0) return shownAt(0);
  if (frozen) return { ...shownAt(at), hidden: state.hidden };
  if (at === state.last) return state;
  const direction = at > state.last ? 1 : -1;
  const anchor = direction === state.direction ? state.anchor : state.last;
  let { hidden } = state;
  if (Math.abs(at - anchor) >= SCROLL_DISTANCE) {
    if (direction > 0) hidden = true;
    else if (!following) hidden = false;
  }
  return { hidden, last: at, anchor, direction };
}

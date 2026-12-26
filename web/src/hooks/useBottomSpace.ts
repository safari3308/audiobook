import { useEffect } from 'react';

/**
 * Tells the rest of the page how much of its bottom the bars take: `--bottom-stack` with everything shown, which
 * the end of a page and scrolling into view keep free, and `--bottom-visible` as it is now, to stand on.
 */
export function useBottomSpace(full: number, visible: number) {
  useEffect(() => {
    const { style } = document.documentElement;
    style.setProperty('--bottom-stack', `${full}px`);
    style.setProperty('--bottom-visible', `${visible}px`);
    return () => {
      style.removeProperty('--bottom-stack');
      style.removeProperty('--bottom-visible');
    };
  }, [full, visible]);
}

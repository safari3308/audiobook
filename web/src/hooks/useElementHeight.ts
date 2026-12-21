import { useCallback, useEffect, useRef, useState } from 'react';

/** Tracks an element's height (0 until measured). Attach the returned ref callback to the element. */
export function useElementHeight(): [(el: HTMLElement | null) => void, number] {
  const [height, setHeight] = useState(0);
  const observer = useRef<ResizeObserver | null>(null);
  const element = useRef<HTMLElement | null>(null);

  const measure = useCallback(() => setHeight(element.current?.clientHeight ?? 0), []);
  const ref = useCallback(
    (el: HTMLElement | null) => {
      observer.current?.disconnect();
      element.current = el;
      if (!el) return;
      measure();
      if (typeof ResizeObserver !== 'undefined') {
        observer.current = new ResizeObserver(measure);
        observer.current.observe(el);
      }
    },
    [measure]
  );

  useEffect(() => {
    // Without ResizeObserver a window resize is the only signal we get.
    if (typeof ResizeObserver !== 'undefined') return;
    window.addEventListener('resize', measure);
    return () => window.removeEventListener('resize', measure);
  }, [measure]);
  useEffect(() => () => observer.current?.disconnect(), []);

  return [ref, height];
}

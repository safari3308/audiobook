import { useCallback, useEffect, useRef, type RefObject } from 'react';

const focusLost = () => !document.activeElement || document.activeElement === document.body;

/**
 * Keeps the keyboard's place in a Chapter's text. Editing, deleting or splitting takes away the button that was
 * used, which would drop the focus to the page. Call the returned function with the paragraph before the change:
 * the focus then goes to the paragraph that has that place afterwards. With `arrived` the text itself gets the
 * focus when the Chapter first shows. Focus the author has moved elsewhere is left alone.
 */
export function useKeepPlace({ text, paragraphs, busy, arrived }: { text: RefObject<HTMLElement | null>; paragraphs: unknown[] | null; busy: boolean; arrived: boolean }) {
  const place = useRef<{ index: number; before: unknown[] | null } | null>(null);
  const waiting = useRef(arrived);
  useEffect(() => {
    if (!paragraphs) return;
    if (waiting.current) {
      waiting.current = false;
      if (focusLost()) text.current?.focus({ preventScroll: true });
    }
    const p = place.current;
    if (!p || busy) return;
    if (focusLost()) text.current?.querySelector<HTMLElement>(`[data-paragraph="${Math.min(p.index, paragraphs.length - 1)}"]`)?.focus({ preventScroll: true });
    if (p.before !== paragraphs) place.current = null; // the new text is here
  }, [text, paragraphs, busy]);
  return useCallback(
    (index: number) => {
      place.current = { index, before: paragraphs };
    },
    [paragraphs]
  );
}

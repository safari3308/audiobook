import { useCallback, useEffect, useRef, useState } from 'react';

/**
 * State of an inline confirm: whether it is showing, and where focus goes when it closes (back to the button
 * that opened it, which stays focusable, or to `fallback` when that button is gone).
 */
export function useConfirm() {
  const [asking, setAsking] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  const fallback = useRef<HTMLElement>(null);
  const was = useRef(false);
  const ask = useCallback(() => setAsking(true), []);
  const close = useCallback(() => setAsking(false), []);
  useEffect(() => {
    if (was.current && !asking) (trigger.current ?? fallback.current)?.focus();
    was.current = asking;
  }, [asking]);
  return { asking, ask, close, trigger, fallback };
}

import { useCallback, useEffect, useRef, useState, type KeyboardEvent, type PointerEvent } from 'react';
import { KEY_STEP, KEY_STEP_LARGE, MIN_PANEL_HEIGHT } from '../lib/panelLayout';

interface Options {
  height: number;
  maxHeight: number;
  /** Called once when a drag ends and on every key press, never per pointer move. */
  onCommit: (height: number) => void;
}

/**
 * Resizing the bottom panel by its top edge. A drag moves a live height at most once per animation frame and
 * commits (and so persists) only on release; the keyboard changes the height by 16 px per arrow key (64 px with
 * Shift or Page keys), Home and End jump to the limits. Dragging up grows the panel.
 */
export function usePanelResize({ height, maxHeight, onCommit }: Options) {
  const [live, setLive] = useState<number | null>(null);
  const drag = useRef<{ startY: number; startHeight: number; latest: number } | null>(null);
  const frame = useRef(0);
  const limit = useCallback((h: number) => Math.round(Math.min(maxHeight, Math.max(MIN_PANEL_HEIGHT, h))), [maxHeight]);

  useEffect(() => () => cancelAnimationFrame(frame.current), []);

  const onPointerDown = (e: PointerEvent<HTMLElement>) => {
    if (e.button !== 0) return;
    e.preventDefault();
    e.currentTarget.setPointerCapture?.(e.pointerId);
    drag.current = { startY: e.clientY, startHeight: height, latest: height };
    setLive(height);
  };
  const onPointerMove = (e: PointerEvent<HTMLElement>) => {
    const d = drag.current;
    if (!d) return;
    d.latest = limit(d.startHeight + (d.startY - e.clientY));
    if (!frame.current) {
      frame.current = requestAnimationFrame(() => {
        frame.current = 0;
        if (drag.current) setLive(drag.current.latest);
      });
    }
  };
  const end = (commit: boolean) => {
    const d = drag.current;
    drag.current = null;
    cancelAnimationFrame(frame.current);
    frame.current = 0;
    setLive(null);
    if (d && commit && d.latest !== d.startHeight) onCommit(d.latest);
  };
  const onKeyDown = (e: KeyboardEvent<HTMLElement>) => {
    const step = e.shiftKey ? KEY_STEP_LARGE : KEY_STEP;
    let next: number | null = null;
    if (e.key === 'ArrowUp') next = height + step;
    else if (e.key === 'ArrowDown') next = height - step;
    else if (e.key === 'PageUp') next = height + KEY_STEP_LARGE;
    else if (e.key === 'PageDown') next = height - KEY_STEP_LARGE;
    else if (e.key === 'Home') next = MIN_PANEL_HEIGHT;
    else if (e.key === 'End' && Number.isFinite(maxHeight)) next = maxHeight;
    if (next === null) return;
    e.preventDefault();
    onCommit(limit(next));
  };

  return {
    /** Height to draw: the live drag height while dragging, else the committed one. */
    height: live ?? height,
    dragging: live !== null,
    handleProps: {
      onPointerDown,
      onPointerMove,
      onPointerUp: () => end(true),
      onPointerCancel: () => end(false),
      onLostPointerCapture: () => end(true),
      onKeyDown,
    },
  };
}

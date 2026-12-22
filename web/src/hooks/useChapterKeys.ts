import { useEffect, useRef } from 'react';

const TEXT_FIELD = 'input:not([type="checkbox"]), textarea, select, [contenteditable]:not([contenteditable="false"]), [role="textbox"]';

/**
 * Alt+Up and Alt+Down call `onStep`. Text fields keep the keys (macOS moves by paragraph with them), and
 * while a paragraph is being edited they do nothing, because leaving the Chapter would lose the typed text.
 */
export function useChapterKeys(onStep: (delta: 1 | -1) => void) {
  const latest = useRef(onStep);
  useEffect(() => {
    latest.current = onStep;
  });
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!e.altKey || e.ctrlKey || e.metaKey || e.shiftKey || e.isComposing) return;
      if (e.key !== 'ArrowUp' && e.key !== 'ArrowDown') return;
      if ((e.target as HTMLElement | null)?.closest?.(TEXT_FIELD) || document.querySelector('[aria-modal="true"], [role="menu"], [data-paragraph-editor]')) return;
      e.preventDefault();
      latest.current(e.key === 'ArrowDown' ? 1 : -1);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);
}

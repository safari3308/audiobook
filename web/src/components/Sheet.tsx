import { useCallback, useEffect, useRef, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { ChevronDown } from 'lucide-react';
import { useModalKeys } from '../hooks/useModalKeys';
import { useReturnFocus } from '../hooks/useReturnFocus';
import { dropSelection } from '../hooks/useTextSelection';
import { useTouchClicks } from '../hooks/useTouchClicks';

interface Props {
  label: string;
  closeLabel: string;
  children: ReactNode;
  onClose: () => void;
}

/** A modal sheet from the bottom, over the page. Mounted only while open. */
export function Sheet({ label, closeLabel, children, onClose }: Props) {
  const root = useRef<HTMLDivElement | null>(null);
  const close = useRef<HTMLButtonElement>(null);
  const touchClicks = useTouchClicks();
  // All of it stands over the text, where selected lines may lie under it.
  const over = useCallback(
    (element: HTMLDivElement | null) => {
      root.current = element;
      const undo = touchClicks(element);
      // With a cleanup React does not call the ref with null. The element stays in `root` for the focus to
      // be given back from it.
      return undo;
    },
    [touchClicks]
  );
  useReturnFocus(root, close);
  useModalKeys(root, onClose);
  useEffect(() => dropSelection(), []);
  // Outside the bottom stack, which a transform may move.
  return createPortal(
    <div
      data-over-text
      className="fixed inset-0 z-30 flex items-end justify-center bg-black/60"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        ref={over}
        role="dialog"
        aria-modal="true"
        aria-label={label}
        className="grid max-h-[90dvh] w-full max-w-3xl grid-cols-[minmax(0,1fr)] gap-3 overflow-y-auto overscroll-contain rounded-t-2xl bg-surface p-4 pb-[max(1rem,env(safe-area-inset-bottom))] wrap-anywhere shadow-2xl"
      >
        <button ref={close} type="button" aria-label={closeLabel} onClick={onClose} className="flex size-12 min-h-[48px] min-w-[48px] items-center justify-center justify-self-end rounded-full bg-surface-high">
          <ChevronDown size={24} aria-hidden />
        </button>
        {children}
      </div>
    </div>,
    document.body
  );
}

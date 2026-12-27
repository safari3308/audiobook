import { useEffect, useRef, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { useLingui } from '@lingui/react/macro';
import { ChevronDown } from 'lucide-react';
import { useModalKeys } from '../hooks/useModalKeys';
import { useReturnFocus } from '../hooks/useReturnFocus';
import { dropSelection } from '../hooks/useTextSelection';

/** The full player over the page. Mounted only while open. */
export function PlayerSheet({ children, onClose }: { children: ReactNode; onClose: () => void }) {
  const { t } = useLingui();
  const root = useRef<HTMLDivElement>(null);
  const close = useRef<HTMLButtonElement>(null);
  useReturnFocus(root, close);
  useModalKeys(root, onClose);
  useEffect(() => dropSelection(), []);
  // Outside the bottom stack, which a transform may move.
  return createPortal(
    <div
      className="fixed inset-0 z-30 flex items-end justify-center bg-black/60"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        ref={root}
        role="dialog"
        aria-modal="true"
        aria-label={t`Playback`}
        className="grid max-h-[90dvh] w-full max-w-3xl grid-cols-[minmax(0,1fr)] gap-3 overflow-y-auto overscroll-contain rounded-t-2xl bg-surface p-4 pb-[max(1rem,env(safe-area-inset-bottom))] wrap-anywhere shadow-2xl"
      >
        <button ref={close} type="button" aria-label={t`Close the player`} onClick={onClose} className="flex size-12 min-h-[48px] min-w-[48px] items-center justify-center justify-self-end rounded-full bg-surface-high">
          <ChevronDown size={24} aria-hidden />
        </button>
        {children}
      </div>
    </div>,
    document.body
  );
}

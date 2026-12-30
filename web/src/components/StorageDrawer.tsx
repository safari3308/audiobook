import { useEffect, useRef, type ReactNode } from 'react';
import { X } from 'lucide-react';
import { useLingui } from '@lingui/react/macro';
import { focusables, useReturnFocus } from '../hooks/useReturnFocus';

interface Props {
  title: ReactNode;
  busy?: boolean;
  onClose: () => void;
  children: ReactNode;
}

/**
 * Right slide-over drawer on desktop (lg:) and full-width sheet on mobile (< lg) for the Storage form.
 * Closes on Escape or backdrop click (unless busy) and restores focus to the trigger on close.
 */
export function StorageDrawer({ title, busy = false, onClose, children }: Props) {
  const { t } = useLingui();
  const panelRef = useRef<HTMLDivElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);
  useReturnFocus(panelRef, closeRef);

  useEffect(() => {
    function handleKeyDown(e: KeyboardEvent) {
      // Ignore keys when a modal alertdialog sits above the drawer.
      if (document.querySelector('[role="alertdialog"]')) return;
      if (e.key === 'Escape' && !busy && !e.isComposing) {
        e.preventDefault();
        onClose();
        return;
      }
      if (e.key === 'Tab') {
        const list = focusables(panelRef.current);
        if (list.length === 0) {
          e.preventDefault();
          return;
        }
        const first = list[0];
        const last = list[list.length - 1];
        const active = document.activeElement;
        if (!panelRef.current?.contains(active)) {
          e.preventDefault();
          (e.shiftKey ? last : first).focus();
        } else if (e.shiftKey && active === first) {
          e.preventDefault();
          last.focus();
        } else if (!e.shiftKey && active === last) {
          e.preventDefault();
          first.focus();
        }
      }
    }
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [busy, onClose]);

  return (
    <div className="fixed inset-0 z-40 flex justify-end">
      <div
        aria-hidden="true"
        onClick={() => {
          if (!busy) onClose();
        }}
        className="fixed inset-0 bg-black/60 backdrop-blur-[1px]"
      />
      <div
        ref={panelRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby="storage-drawer-title"
        className="relative z-10 flex h-full w-full flex-col bg-surface-low shadow-2xl lg:max-w-xl lg:border-l lg:border-surface-high"
      >
        <div className="flex items-center justify-between gap-3 border-b border-surface-high px-5 py-4">
          <h3 id="storage-drawer-title" className="text-lg font-semibold">
            {title}
          </h3>
          <button
            ref={closeRef}
            type="button"
            disabled={busy}
            aria-label={t`Close`}
            onClick={onClose}
            className="flex size-11 shrink-0 items-center justify-center rounded-full text-on-surface-variant hover:bg-surface-high hover:text-on-surface disabled:opacity-50"
          >
            <X size={20} aria-hidden="true" />
          </button>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto px-5 py-4 pb-[calc(var(--bottom-stack,0px)+1.5rem)]">
          {children}
        </div>
      </div>
    </div>
  );
}

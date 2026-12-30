import { useRef, type KeyboardEvent, type ReactNode } from 'react';
import { Trans } from '@lingui/react/macro';
import { focusables, useReturnFocus } from '../hooks/useReturnFocus';

interface Props {
  title: ReactNode;
  children: ReactNode;
  confirmLabel: ReactNode;
  /** What does not fit in a sentence, such as a list; shown below the text. */
  detail?: ReactNode;
  onConfirm: () => void;
  onCancel: () => void;
  /** A milder way out, shown between Cancel and the confirming button. */
  alternative?: { label: ReactNode; onSelect: () => void };
  /** Disables action buttons while a confirmed request is in flight. */
  busy?: boolean;
}

/** A modal question. Focus starts on Cancel and stays inside, Escape cancels, and closing gives focus back. */
export function ConfirmDialog({ title, children, confirmLabel, detail, onConfirm, onCancel, alternative, busy }: Props) {
  const root = useRef<HTMLDivElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  useReturnFocus(root, cancel);

  function onKeyDown(e: KeyboardEvent) {
    e.stopPropagation(); // what is behind the dialog must not react to its keys
    if (e.key === 'Escape') {
      e.preventDefault();
      if (!busy) onCancel();
    } else if (e.key === 'Tab') {
      const list = focusables(root.current);
      const edge = e.shiftKey ? list[0] : list.at(-1);
      if (document.activeElement === edge) {
        e.preventDefault();
        (e.shiftKey ? list.at(-1) : list[0])?.focus();
      }
    }
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4">
      <div ref={root} role="alertdialog" aria-modal="true" aria-labelledby="confirm-title" aria-describedby="confirm-text" onKeyDown={onKeyDown} className="w-full max-w-sm rounded-2xl bg-surface-high p-6">
        <h2 id="confirm-title" className="text-lg font-semibold">
          {title}
        </h2>
        <p id="confirm-text" className="mt-2 text-sm text-on-surface-variant">
          {children}
        </p>
        {detail}
        <div className="mt-6 flex flex-wrap justify-end gap-3 whitespace-nowrap">
          <button ref={cancel} type="button" disabled={busy} onClick={onCancel} className="min-h-11 rounded-full px-4 text-sm disabled:opacity-50">
            <Trans>Cancel</Trans>
          </button>
          {alternative ? (
            <button type="button" disabled={busy} onClick={alternative.onSelect} className="min-h-11 rounded-full bg-surface-highest px-4 text-sm disabled:opacity-50">
              {alternative.label}
            </button>
          ) : null}
          <button type="button" disabled={busy} onClick={onConfirm} className="min-h-11 rounded-full bg-error px-4 text-sm font-semibold text-black disabled:opacity-50">
            {confirmLabel}
          </button>
        </div>
      </div>
    </div>
  );
}

import { useEffect, useId, useRef, type ReactNode } from 'react';
import { Trans } from '@lingui/react/macro';

interface Props {
  /** The question; it names what will be deleted. */
  message: ReactNode;
  confirmLabel: ReactNode;
  busy?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

/**
 * A confirm that sits in the page instead of covering it. Focus starts on Cancel, Escape cancels, and the
 * caller returns focus when it closes (see `useConfirm`). It is not modal, so panel shortcuts keep working.
 */
export function InlineConfirm({ message, confirmLabel, busy = false, onConfirm, onCancel }: Props) {
  const cancel = useRef<HTMLButtonElement>(null);
  const id = useId();
  useEffect(() => cancel.current?.focus(), []);
  return (
    <div
      role="alertdialog"
      aria-labelledby={id}
      onKeyDown={(e) => {
        if (e.key === 'Escape') {
          e.stopPropagation();
          onCancel();
        }
      }}
      className="flex flex-wrap items-center justify-end gap-x-3 gap-y-2 rounded-lg border border-error/50 bg-surface-low px-3 py-2 text-sm"
    >
      <p id={id} className="min-w-0 basis-full">{message}</p>
      <button type="button" ref={cancel} disabled={busy} onClick={onCancel} className="min-h-8 rounded-md bg-surface-high px-3 text-sm hover:bg-surface-highest disabled:opacity-50">
        <Trans>Cancel</Trans>
      </button>
      <button type="button" disabled={busy} onClick={onConfirm} className="min-h-8 rounded-md bg-error px-3 text-sm font-semibold text-black disabled:opacity-50">
        {confirmLabel}
      </button>
    </div>
  );
}

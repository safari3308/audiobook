import type { ReactNode } from 'react';
import { Trans } from '@lingui/react/macro';

interface Props {
  title: ReactNode;
  children: ReactNode;
  confirmLabel: ReactNode;
  onConfirm: () => void;
  onCancel: () => void;
}

export function ConfirmDialog({ title, children, confirmLabel, onConfirm, onCancel }: Props) {
  return (
    <div className="fixed inset-0 z-10 flex items-center justify-center bg-black/60 p-4">
      <div role="alertdialog" aria-modal="true" aria-labelledby="confirm-title" className="w-full max-w-sm rounded-2xl bg-surface-high p-6">
        <h2 id="confirm-title" className="text-lg font-semibold">
          {title}
        </h2>
        <p className="mt-2 text-sm text-on-surface-variant">{children}</p>
        <div className="mt-6 flex justify-end gap-3">
          <button type="button" onClick={onCancel} className="min-h-11 rounded-full px-4 text-sm">
            <Trans>Cancel</Trans>
          </button>
          <button type="button" onClick={onConfirm} className="min-h-11 rounded-full bg-error px-4 text-sm font-semibold text-black">
            {confirmLabel}
          </button>
        </div>
      </div>
    </div>
  );
}

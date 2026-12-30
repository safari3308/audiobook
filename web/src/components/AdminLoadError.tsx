import { Trans } from '@lingui/react/macro';

interface Props {
  onRetry: () => void;
}

/** Inline error alert with a Retry button for Hosting Admin pages. */
export function AdminLoadError({ onRetry }: Props) {
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-xl bg-surface-low p-4">
      <p role="alert" className="text-sm text-error">
        <Trans>Could not reach the server.</Trans>
      </p>
      <button
        type="button"
        onClick={onRetry}
        className="min-h-11 rounded-full bg-surface-high px-4 text-sm font-medium text-on-surface hover:bg-surface-highest"
      >
        <Trans>Try again</Trans>
      </button>
    </div>
  );
}

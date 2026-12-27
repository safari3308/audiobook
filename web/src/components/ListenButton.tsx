import { Trans } from '@lingui/react/macro';
import type { ListenAction } from '../lib/place';
import { ListenLabel } from './ListenLabel';

interface Props {
  /** Null while the place is not known yet: the button keeps its space and cannot be tapped. */
  action: ListenAction | null;
  onClick: () => void;
}

export function ListenButton({ action, onClick }: Props) {
  return (
    <button
      type="button"
      disabled={action === null}
      onClick={onClick}
      className="inline-flex min-h-11 items-center justify-center rounded-full bg-accent px-5 py-1 text-sm font-semibold text-on-primary disabled:opacity-50"
    >
      {action ? <ListenLabel action={action} /> : <Trans>Loading…</Trans>}
    </button>
  );
}

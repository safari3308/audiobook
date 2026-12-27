import { Trans } from '@lingui/react/macro';
import type { ListenAction } from '../lib/place';

/** What the button of a Book says it does. */
export function ListenLabel({ action }: { action: ListenAction }) {
  if (action === 'continue') return <Trans>Continue listening</Trans>;
  if (action === 'again') return <Trans>Listen again</Trans>;
  return <Trans>Start listening</Trans>;
}

import { Trans } from '@lingui/react/macro';
import type { TtsReach } from '../lib/ttsProblem';

/** Whether the TTS service answers, as a dot and words. */
export function TtsState({ reach }: { reach: TtsReach }) {
  return (
    <p role="status" className="flex items-center gap-1.5 whitespace-nowrap">
      <span aria-hidden="true" className={`size-1.5 rounded-full ${reach === 'reachable' ? 'bg-sky-400' : reach === 'unreachable' ? 'bg-error' : 'bg-outline'}`} />
      {reach === 'reachable' ? <Trans>TTS reachable</Trans> : reach === 'unreachable' ? <Trans>TTS not reachable</Trans> : <Trans>Checking TTS…</Trans>}
    </p>
  );
}

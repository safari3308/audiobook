import { Trans } from '@lingui/react/macro';

/** Said where the audio stops because the rest comes with a later publish. */
export function AudioEndsHere() {
  return (
    <span role="status" className="block text-sm text-on-surface-variant">
      <Trans>The audio ends here for now.</Trans>
    </span>
  );
}

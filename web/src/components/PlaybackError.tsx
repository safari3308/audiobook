import { Trans, useLingui } from '@lingui/react/macro';
import { technicalText, type PlaybackFailure } from '../lib/audioFallback';

/** Says that audio could not be played, and in one small line why, so a Listener can report it. */
export function PlaybackError({ failure, className = '' }: { failure: PlaybackFailure | null; className?: string }) {
  const { t } = useLingui();
  let reason = '';
  if (failure) {
    const { from, code, name, status, firstCode } = failure;
    const source = { network: t`Network`, download: t`Download`, fallback: t`Second try` }[from];
    const details = [
      status ? `HTTP ${status}` : '',
      code ? t`media error ${code}` : '',
      status ? '' : (name ?? ''),
      technicalText(failure.message),
      firstCode ? t`after media error ${firstCode}` : '',
    ].filter(Boolean);
    reason = details.length ? `${source}: ${details.join(' · ')}` : source;
  }
  return (
    <div role="alert" className={`text-error ${className}`}>
      <p>
        <Trans>The audio could not be played.</Trans>
      </p>
      {reason ? <p className="break-words text-xs">{reason}</p> : null}
    </div>
  );
}

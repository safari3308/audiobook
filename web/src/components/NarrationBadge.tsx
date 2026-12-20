import { Trans, Plural } from '@lingui/react/macro';
import { formatDuration, type ChapterNarration } from '../api/narration';

export function NarrationBadge({ status, percent }: { status?: ChapterNarration; percent?: number }) {
  if (!status || status.state === 'none') {
    return (
      <span className="text-xs text-outline">
        <Trans>Not narrated</Trans>
      </span>
    );
  }
  switch (status.state) {
    case 'running':
      return (
        <span className="text-xs text-primary">
          <Trans>Narrating…</Trans>
          {percent !== undefined ? ` ${percent}%` : null}
        </span>
      );
    case 'failed':
      return (
        <span className="text-xs text-error" title={status.error}>
          <Trans>Failed</Trans>
          {status.error ? `: ${status.error}` : null}
        </span>
      );
    case 'stale':
      return (
        <span className="text-xs text-primary">
          <Trans>Outdated, narrate again</Trans>
        </span>
      );
    default:
      return (
        <span className="text-xs text-on-surface-variant">
          {formatDuration(status.durationSeconds)} · <Plural value={status.parts} one="# part" other="# parts" />
        </span>
      );
  }
}

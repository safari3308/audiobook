import { Trans, Plural } from '@lingui/react/macro';
import { formatDuration, type ChapterNarration } from '../api/narration';

const pill = 'inline-block max-w-full whitespace-nowrap rounded-full px-2 py-0.5 text-xs font-medium';

/**
 * A Chapter's narration state as a pill. The words carry the meaning and the colour only backs them up; a
 * failure's message is in the tooltip and in the Problems tab, so the pill stays short.
 */
export function NarrationBadge({ status, percent }: { status?: ChapterNarration; percent?: number }) {
  if (!status || status.state === 'none') {
    return (
      <span className={`${pill} bg-surface-high text-on-surface-variant`}>
        <Trans>Not narrated</Trans>
      </span>
    );
  }
  switch (status.state) {
    case 'running':
      return (
        <span className={`${pill} bg-primary/20 text-primary`}>
          <Trans>Narrating…</Trans>
          {percent !== undefined ? ` ${percent}%` : null}
        </span>
      );
    case 'failed':
      return (
        <span className={`${pill} bg-error/20 text-error ring-1 ring-error/50`} title={status.error}>
          <Trans>Failed</Trans>
        </span>
      );
    case 'stale':
      return (
        <span className={`${pill} bg-accent text-on-primary`}>
          <Trans>Outdated</Trans>
        </span>
      );
    default:
      return (
        <span className={`${pill} bg-surface-high text-on-surface-variant`}>
          {formatDuration(status.durationSeconds)} · <Plural value={status.parts} one="# part" other="# parts" />
        </span>
      );
  }
}

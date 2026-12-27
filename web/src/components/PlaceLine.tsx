import { Trans, useLingui } from '@lingui/react/macro';
import { bookShare, type LocatedPlace } from '../lib/place';
import { formatClock } from '../lib/playback';
import { ProgressBar } from './ProgressBar';

interface Props {
  at: LocatedPlace;
  chapterCount: number;
  durationSeconds: number;
}

/** Where the Listener is in a Book: Chapter, time in it and share of the Book, with a thin line. */
export function PlaceLine({ at, chapterCount, durationSeconds }: Props) {
  const { t } = useLingui();
  const number = at.chapterNumber;
  const time = formatClock(at.chapterSeconds);
  const share = bookShare(at.bookSeconds, durationSeconds);
  return (
    // Spans, so the line may stand inside a button.
    <span className="grid gap-1">
      <span className="text-sm font-medium leading-tight">{at.chapterTitle}</span>
      <span className="text-xs text-on-surface-variant">
        <Trans>
          Chapter {number} of {chapterCount} · {time} · {share}%
        </Trans>
      </span>
      <ProgressBar value={share} max={100} label={t`Share of the book`} className="w-full" />
    </span>
  );
}

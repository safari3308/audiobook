import type { ListenAction, LocatedPlace } from '../lib/place';
import { AudioEndsHere } from './AudioEndsHere';
import { ListenLabel } from './ListenLabel';
import { PlaceLine } from './PlaceLine';

interface Props {
  title: string;
  /** Where the Listener is, or null. */
  at: LocatedPlace | null;
  chapterCount: number;
  durationSeconds: number;
  audioLater: boolean;
  audioEndsForNow: boolean;
  action: ListenAction;
  onClick: () => void;
}

/** One Book of the Reading tab: the same Chapter, time, share and words as its page. */
export function ReadingCard({ title, at, chapterCount, durationSeconds, audioLater, audioEndsForNow, action, onClick }: Props) {
  return (
    <button type="button" onClick={onClick} className="grid w-full gap-2 rounded-2xl bg-surface-low p-4 text-left">
      <span className="font-semibold">{title}</span>
      {at ? <PlaceLine at={at} chapterCount={chapterCount} durationSeconds={durationSeconds} audioLater={audioLater} /> : null}
      {action === 'again' && audioEndsForNow ? <AudioEndsHere /> : null}
      <span className="text-sm font-semibold text-primary">
        <ListenLabel action={action} />
      </span>
    </button>
  );
}

import { Link } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import { Pause, Play, RotateCcw, RotateCw, X } from 'lucide-react';
import { formatClock } from '../lib/playback';
import type { StopReason } from '../lib/timers';
import { PlaybackMessage } from './PlaybackError';

interface Common {
  playing: boolean;
  loading: boolean;
  time: number;
  duration: number;
  failed: boolean;
  /** The failure is that the audio cannot be reached. */
  unreachable?: boolean;
  stoppedBy: StopReason | null;
  onToggle: () => void;
}

/** On the session's listening page. */
interface Here extends Common {
  onSkip: (delta: number) => void;
  onOpen: () => void;
}

/** On any other page. */
interface Away extends Common {
  to: string;
  chapterTitle: string;
  bookTitle: string;
  onClose: () => void;
}

const round = 'flex size-12 min-h-[48px] min-w-[48px] shrink-0 items-center justify-center rounded-full';
// The free area: its ::after covers the whole bar, under the buttons.
const area = 'min-h-12 min-w-28 flex-1 content-center text-left after:absolute after:inset-0';

/** The slim player above the navigation. Presentational. */
export function PlayerBar(p: Here | Away) {
  const { t } = useLingui();
  const away = 'to' in p;
  const left = formatClock(Math.max(0, p.duration - p.time));
  const done = p.duration > 0 ? Math.min(100, (p.time / p.duration) * 100) : 0;
  return (
    <section aria-label={t`Player`} className="pointer-events-auto relative mx-auto w-full max-w-3xl border-t border-surface-high bg-surface-low">
      <div aria-hidden className="h-1 bg-surface-high">
        <div className="h-full bg-accent" style={{ width: `${done}%` }} />
      </div>
      {p.failed ? (
        <p role="alert" className="px-3 pt-1 text-sm text-error">
          <PlaybackMessage unreachable={p.unreachable} />
        </p>
      ) : null}
      {p.stoppedBy ? (
        <p role="status" className="px-3 pt-1 text-sm text-on-surface-variant">
          {p.stoppedBy === 'cap' ? <Trans>Paused because there was no activity for a while.</Trans> : <Trans>Paused by the sleep timer.</Trans>}
        </p>
      ) : null}
      <div className="flex flex-wrap items-center gap-1 px-3 py-1">
        {away ? (
          <Link to={p.to} className={area}>
            <span className="block truncate text-sm font-medium">{p.chapterTitle}</span>
            <span className="block truncate text-xs text-on-surface-variant">{p.bookTitle}</span>
          </Link>
        ) : (
          <button type="button" onClick={p.onOpen} className={`${area} text-sm tabular-nums text-on-surface-variant`}>
            <Trans>{left} left</Trans>
            <span className="sr-only">
              , <Trans>open the player</Trans>
            </span>
          </button>
        )}
        <div className="relative z-10 ml-auto flex items-center gap-1">
          {away ? null : (
            <button type="button" aria-label={t`Back 15 seconds`} onClick={() => p.onSkip(-15)} className={round}>
              <RotateCcw size={20} aria-hidden />
            </button>
          )}
          <button
            type="button"
            aria-label={p.playing ? t`Pause` : t`Play`}
            onClick={p.onToggle}
            disabled={p.loading && !p.playing}
            className={`${round} bg-accent text-on-primary disabled:opacity-60`}
          >
            {p.playing ? <Pause size={24} aria-hidden /> : <Play size={24} aria-hidden />}
          </button>
          {away ? (
            <button type="button" aria-label={t`Stop listening`} onClick={p.onClose} className={round}>
              <X size={22} aria-hidden />
            </button>
          ) : (
            <button type="button" aria-label={t`Forward 30 seconds`} onClick={() => p.onSkip(30)} className={round}>
              <RotateCw size={20} aria-hidden />
            </button>
          )}
        </div>
      </div>
    </section>
  );
}

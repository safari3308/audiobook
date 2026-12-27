import { Trans, useLingui } from '@lingui/react/macro';
import { Pause, Play, RotateCcw, RotateCw, SkipBack, SkipForward } from 'lucide-react';
import { formatClock, MAX_SPEED, MIN_SPEED, SPEED_STEP } from '../lib/playback';

interface Props {
  playing: boolean;
  loading: boolean;
  time: number;
  duration: number;
  speed: number;
  hasPrevious: boolean;
  hasNext: boolean;
  onToggle: () => void;
  onSeek: (seconds: number) => void;
  onSkip: (delta: number) => void;
  onSpeed: (speed: number) => void;
  onPrevious: () => void;
  onNext: () => void;
}

const round = 'flex size-12 shrink-0 items-center justify-center rounded-full bg-surface-high disabled:opacity-40';

/** Transport controls, scrubber and speed slider. Presentational: all state comes from usePlayer. */
export function PlayerControls(p: Props) {
  const { t } = useLingui();
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3 rounded-2xl bg-surface-low px-2 py-4 min-[375px]:px-4">
      <div className="grid gap-1">
        <input
          type="range"
          aria-label={t`Position`}
          min={0}
          max={Math.max(1, Math.round(p.duration))}
          step={1}
          value={Math.min(Math.round(p.time), Math.round(p.duration))}
          onChange={(e) => p.onSeek(Number(e.target.value))}
          className="w-full"
        />
        <div className="flex justify-between text-xs text-on-surface-variant">
          <span>{formatClock(p.time)}</span>
          <span>-{formatClock(Math.max(0, p.duration - p.time))}</span>
        </div>
      </div>

      {/* Below 375 px there is only room for a small gap. Auto margins, unlike justify-center, never push a too wide row off the left edge. */}
      <div className="flex items-center gap-1 min-[375px]:gap-3 *:first:ml-auto *:last:mr-auto">
        <button type="button" aria-label={t`Previous chapter`} disabled={!p.hasPrevious} onClick={p.onPrevious} className={round}>
          <SkipBack size={20} aria-hidden />
        </button>
        <button type="button" aria-label={t`Back 15 seconds`} onClick={() => p.onSkip(-15)} className={round}>
          <RotateCcw size={20} aria-hidden />
        </button>
        <button
          type="button"
          aria-label={p.playing ? t`Pause` : t`Play`}
          onClick={p.onToggle}
          disabled={p.loading && !p.playing}
          className="flex size-16 shrink-0 items-center justify-center rounded-full bg-accent text-on-primary disabled:opacity-60"
        >
          {p.playing ? <Pause size={28} aria-hidden /> : <Play size={28} aria-hidden />}
        </button>
        <button type="button" aria-label={t`Forward 30 seconds`} onClick={() => p.onSkip(30)} className={round}>
          <RotateCw size={20} aria-hidden />
        </button>
        <button type="button" aria-label={t`Next chapter`} disabled={!p.hasNext} onClick={p.onNext} className={round}>
          <SkipForward size={20} aria-hidden />
        </button>
      </div>

      <label className="grid gap-1 text-sm">
        <span className="flex justify-between">
          <Trans>Speed</Trans>
          <span>{p.speed.toFixed(2)}×</span>
        </span>
        <input
          type="range"
          aria-label={t`Playback speed`}
          min={MIN_SPEED}
          max={MAX_SPEED}
          step={SPEED_STEP}
          value={p.speed}
          onChange={(e) => p.onSpeed(Number(e.target.value))}
          className="w-full"
        />
      </label>
    </div>
  );
}

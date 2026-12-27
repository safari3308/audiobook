import { Trans, useLingui } from '@lingui/react/macro';
import { Moon } from 'lucide-react';
import { formatClock } from '../lib/playback';
import { SLEEP_MINUTES, type SleepTimer, type StopReason } from '../lib/timers';

interface Props {
  sleep: SleepTimer;
  secondsLeft: number;
  stoppedBy: StopReason | null;
  onChange: (choice: number | 'chapter' | null) => void;
}

/** Sleep Timer picker, plus a note when a timer or the Unattended Cap paused the audio. */
export function TimerControls({ sleep, secondsLeft, stoppedBy, onChange }: Props) {
  const { t } = useLingui();
  const value = sleep === null ? 'off' : sleep.kind === 'chapter' ? 'chapter' : 'timer';
  return (
    <div className="grid gap-2 rounded-2xl bg-surface-low p-4">
      <label className="flex flex-wrap items-center justify-between gap-3 text-sm">
        <span className="flex items-center gap-2">
          <Moon size={18} aria-hidden />
          <Trans>Sleep timer</Trans>
        </span>
        <select
          aria-label={t`Sleep timer`}
          value={value === 'timer' ? 'running' : value}
          onChange={(e) => {
            const v = e.target.value;
            if (v === 'running') return; // the label of the timer already counting down
            onChange(v === 'off' ? null : v === 'chapter' ? 'chapter' : Number(v));
          }}
          className="min-h-12 rounded-xl bg-surface-high px-3"
        >
          <option value="off">{t`Off`}</option>
          {value === 'timer' ? <option value="running">{t`Running`}</option> : null}
          {SLEEP_MINUTES.map((m) => (
            <option key={m} value={m}>
              {t`${m} minutes`}
            </option>
          ))}
          <option value="chapter">{t`End of chapter`}</option>
        </select>
      </label>
      {sleep?.kind === 'minutes' ? (
        <p className="text-xs text-on-surface-variant">
          <Trans>Stops in {formatClock(secondsLeft)}</Trans>
        </p>
      ) : null}
      {stoppedBy ? (
        <p role="status" className="text-sm text-on-surface-variant">
          {stoppedBy === 'cap' ? (
            <Trans>Paused because there was no activity for a while.</Trans>
          ) : (
            <Trans>Paused by the sleep timer.</Trans>
          )}
        </p>
      ) : null}
    </div>
  );
}

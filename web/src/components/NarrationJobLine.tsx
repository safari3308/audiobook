import { Plural, Trans, useLingui } from '@lingui/react/macro';
import type { NarrationJob } from '../api/narration';
import { NARRATE_REASON_ID } from './BookActionBar';
import { ProgressBar } from './ProgressBar';

interface Props {
  job: NarrationJob;
  /** Title of the Chapter being narrated. */
  chapterTitle?: string;
  /** Included Chapters whose audio is still outdated. */
  outdated: number;
  /** Chapters a paused job still has to narrate. */
  remaining: number;
  onPause: () => void;
  onResume: () => void;
  /** A request of narration is under way. */
  busy: boolean;
  /** Why narration cannot start now; empty when it can. Pause is never blocked. */
  blocked: string;
}

/** The job line at the top of the Console: how far the running job is, or how the last one ended. */
export function NarrationJobLine({ job, chapterTitle, outdated, remaining, onPause, onResume, busy, blocked }: Props) {
  const { t } = useLingui();
  const percent = job.chunksTotal > 0 ? Math.round((job.chunksDone / job.chunksTotal) * 100) : 0;
  // The line counts Chapters when the job has a plan; older snapshots without one fall back to passages.
  const planned = job.plan?.length ?? 0;
  const done = job.finished?.length ?? 0;
  const jobPercent = planned > 0 ? Math.round((done / planned) * 100) : percent;
  const button = 'min-h-8 rounded-lg bg-surface-high px-3 text-xs text-primary hover:bg-surface-highest focus-visible:outline focus-visible:outline-primary disabled:opacity-40';
  const resumable = job.state === 'cancelled' && !job.voiceChanged && remaining > 0;
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
    <div role="status" className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-sm">
      {job.state === 'running' ? (
        <>
          <p className="font-medium">{planned > 0 ? <Trans>Narrating {done} of {planned} chapters</Trans> : <Trans>Narrating</Trans>}</p>
          <ProgressBar value={planned > 0 ? done : job.chunksDone} max={planned > 0 ? planned : job.chunksTotal} label={t`Narration progress`} className="w-32" />
          <p className="font-mono text-xs text-primary">{jobPercent}%</p>
          {chapterTitle && job.chapterNumber && planned > 0 ? (
            <p className="min-w-0 max-w-full truncate" title={chapterTitle}>
              <Trans>
                Chapter {job.chapterNumber} of {planned}: {chapterTitle}
              </Trans>
            </p>
          ) : null}
          <p className="text-xs text-on-surface-variant">
            <Trans>
              Narrating… {percent}% ({job.chunksDone} of {job.chunksTotal} passages)
            </Trans>
          </p>
        </>
      ) : null}
      {job.state === 'done' ? (
        <p className="text-on-surface-variant">
          {outdated > 0 ? (
            <Plural value={outdated} one="Narration finished, but # chapter is still outdated." other="Narration finished, but # chapters are still outdated." />
          ) : (
            <Trans>Narration finished.</Trans>
          )}
        </p>
      ) : null}
      {job.state === 'cancelled' ? (
        <p className="text-on-surface-variant">
          {job.voiceChanged ? (
            <Trans>Narration was paused, then the voice changed. Narrate remaining uses the new voice.</Trans>
          ) : remaining > 0 ? (
            <Trans>Narration paused. Finished passages are kept; Resume continues with the remaining chapters.</Trans>
          ) : (
            <Trans>Narration stopped. Finished passages are kept and will be reused.</Trans>
          )}
        </p>
      ) : null}
      {job.state === 'failed' ? (
        <p className="text-error">
          <Trans>Some chapters failed. See the Problems tab.</Trans>
        </p>
      ) : null}
    </div>
    {job.state === 'running' ? (
      <button type="button" disabled={busy} onClick={onPause} className={button}>
        <Trans>Pause narration</Trans>
      </button>
    ) : null}
    {resumable ? (
      <button type="button" disabled={busy || blocked !== ''} aria-describedby={blocked && !busy ? NARRATE_REASON_ID : undefined} onClick={onResume} className={button}>
        <Trans>Resume narration</Trans>
      </button>
    ) : null}
    </div>
  );
}

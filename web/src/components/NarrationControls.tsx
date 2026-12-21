import { useEffect, useRef, useState } from 'react';
import { Plural, Trans, useLingui } from '@lingui/react/macro';
import type { BookDetail } from '../api/books';
import { narrationApi, remainingChapters, type NarrationInfo, type TtsStatus } from '../api/narration';
import type { AsyncState } from '../hooks/useAsync';
import { outdatedIds } from '../lib/narrationState';
interface Props {
  book: BookDetail;
  narration: NarrationInfo | null;
  /** The TTS service status; the page owns it so the status bar shares it. */
  tts: AsyncState<TtsStatus>;
  onChanged: () => void;
  /** Tells the page the picked voice and speed while they differ from the saved ones (null when they match), so a chapter's Narrate again can save them first. */
  onPickChange?: (pick: { voice: string; speed: number } | null) => void;
}

/** The Narration tab of the bottom panel: voice, speed, Preview / Save voice, Narrate / Pause / Resume, the job line. */
export function NarrationControls({ book, narration, tts, onChanged, onPickChange }: Props) {
  const { t } = useLingui();
  const [voice, setVoice] = useState(book.voice);
  const [speed, setSpeed] = useState(book.speed || 1);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const player = useRef<HTMLAudioElement | null>(null);
  const objectUrl = useRef<string | null>(null);

  function releasePreview() {
    player.current?.pause();
    if (objectUrl.current) URL.revokeObjectURL(objectUrl.current);
    objectUrl.current = null;
  }
  useEffect(() => releasePreview, []);

  const job = narration?.job ?? null;
  const running = job?.state === 'running';
  const dirty = voice !== book.voice || speed !== (book.speed || 1);
  const ready = tts.status === 'ready' && tts.data.reachable && tts.data.ffmpeg;
  useEffect(() => onPickChange?.(dirty ? { voice, speed } : null), [dirty, voice, speed, onPickChange]);
  const included = new Set(book.chapters.filter((c) => !c.excluded).map((c) => c.id));
  const remaining = remainingChapters(job).filter((id) => included.has(id));
  const states = new Map((narration?.chapters ?? []).map((c) => [c.id, c.state]));
  const outdated = outdatedIds(book.chapters, narration?.chapters);
  const pending = book.chapters.filter((c) => !c.excluded && states.get(c.id) !== 'ready').length;
  const runningChapter = book.chapters.find((c) => c.id === job?.chapterId);
  // Why the controls are disabled, in words next to them (a tooltip is invisible to most people and to touch).
  const allNarrated = !running && included.size > 0 && pending === 0 && !dirty;
  const reason = running ? t`Narration is running` : allNarrated ? t`All chapters are narrated` : '';
  const reasonId = `narration-reason-${book.id}`;
  const describedBy = reason ? reasonId : undefined;

  async function guard(action: () => Promise<unknown>) {
    setBusy(true);
    setError('');
    try {
      await action();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  const preview = () =>
    guard(async () => {
      const blob = await narrationApi.preview(voice, book.language, speed);
      releasePreview();
      objectUrl.current = URL.createObjectURL(blob);
      const audio = new Audio(objectUrl.current);
      player.current = audio;
      audio.addEventListener('ended', releasePreview);
      try {
        await audio.play();
      } catch (err) {
        releasePreview();
        throw err;
      }
    });

  const narrate = () =>
    guard(async () => {
      if (dirty) await narrationApi.setVoice(book.id, voice, speed);
      await narrationApi.start(book.id);
      onChanged();
    });

  const pause = () =>
    guard(async () => {
      await narrationApi.cancel(book.id);
      onChanged();
    });

  const resume = () =>
    guard(async () => {
      await narrationApi.start(book.id, remaining);
      onChanged();
    });

  const narrateOutdated = () =>
    guard(async () => {
      await narrationApi.start(book.id, outdated);
      onChanged();
    });

  const saveVoice = () =>
    guard(async () => {
      await narrationApi.setVoice(book.id, voice, speed);
      onChanged();
    });

  const voices = tts.status === 'ready' ? tts.data.voices : [];
  const percent = job && job.chunksTotal > 0 ? Math.round((job.chunksDone / job.chunksTotal) * 100) : 0;
  // The job line counts Chapters when the job has a plan; older snapshots without one fall back to passages.
  const planned = job?.plan?.length ?? 0;
  const chaptersDone = job?.finished?.length ?? 0;
  const jobPercent = planned > 0 ? Math.round((chaptersDone / planned) * 100) : percent;

  const secondary = 'min-h-8 rounded-md border border-surface-high bg-surface-high px-3 text-sm hover:bg-surface-highest disabled:opacity-50 disabled:hover:bg-surface-high';
  const primary = 'min-h-8 rounded-md bg-accent px-4 text-sm font-semibold text-on-primary disabled:opacity-50';

  return (
    <section className="grid grid-cols-[minmax(0,1fr)] gap-2" aria-label={t`Narration`}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <label className="flex items-center gap-2 text-sm">
          <Trans>Voice</Trans>
          <select
            aria-label={t`Narrator voice`}
            value={voice}
            onChange={(e) => setVoice(e.target.value)}
            disabled={running}
            aria-describedby={describedBy}
            className="min-h-8 w-48 rounded-md bg-surface-high px-2 text-sm"
          >
            <option value="">{t`Choose a voice`}</option>
            {voices.map((v) => (
              <option key={v.id} value={v.id}>
                {v.name} {v.description ? `· ${v.description}` : ''}
              </option>
            ))}
            {voice && !voices.some((v) => v.id === voice) ? <option value={voice}>{voice}</option> : null}
          </select>
        </label>
        <label className="flex items-center gap-2 text-sm">
          <Trans>Speed</Trans>
          <input
            type="range"
            aria-label={t`Speed`}
            min={0.5}
            max={1.5}
            step={0.05}
            value={speed}
            onChange={(e) => setSpeed(Number(e.target.value))}
            disabled={running}
            aria-describedby={describedBy}
            className="w-28"
          />
          <span className="w-12 font-mono text-xs text-on-surface-variant">
            <Trans>{speed.toFixed(2)}×</Trans>
          </span>
        </label>
        <button type="button" disabled={busy || !voice || !ready} onClick={preview} className={secondary}>
          <Trans>Preview voice</Trans>
        </button>
        <button type="button" disabled={busy || !dirty || running} aria-describedby={running ? reasonId : undefined} onClick={saveVoice} className={secondary}>
          <Trans>Save voice</Trans>
        </button>
        {reason ? (
          <p id={reasonId} className="text-xs text-on-surface-variant">
            {reason}
          </p>
        ) : null}
        <div className="ml-auto flex gap-2">
          {running ? (
            <button type="button" disabled={busy} onClick={pause} className={primary}>
              <Trans>Pause</Trans>
            </button>
          ) : (
            <>
              {remaining.length > 0 && !dirty ? (
                <button type="button" disabled={busy || !voice || !ready} onClick={resume} className={primary}>
                  <Trans>Resume</Trans>
                </button>
              ) : null}
              <button
                type="button"
                title={t`Narrate all narrates new and outdated chapters and skips the ones that are up to date. Use Narrate again on a chapter to replace its audio.`}
                disabled={busy || !voice || !ready || (pending === 0 && !dirty)}
                aria-describedby={allNarrated ? reasonId : undefined}
                onClick={narrate}
                className={remaining.length > 0 && !dirty ? secondary : primary}
              >
                <Trans>Narrate all chapters</Trans>
              </button>
            </>
          )}
        </div>
      </div>

      {outdated.length > 0 && !running && !dirty ? (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-lg bg-surface-low px-3 py-2 text-sm">
          <p role="status">
            <Plural value={outdated.length} one="# chapter is outdated" other="# chapters are outdated" />
          </p>
          <button type="button" disabled={busy || !voice || !ready} onClick={narrateOutdated} className={primary}>
            <Trans>Narrate them now</Trans>
          </button>
        </div>
      ) : null}

      {tts.status === 'loading' ? (
        <p role="status" className="text-sm text-on-surface-variant">
          <Trans>Checking the TTS service…</Trans>
        </p>
      ) : null}
      {tts.status === 'error' ? (
        <p role="alert" className="text-sm text-error">
          {tts.message}
        </p>
      ) : null}
      {tts.status === 'ready' && !tts.data.reachable ? (
        <p role="alert" className="text-sm text-error">
          <Trans>The TTS service is not reachable. Start vieneu-tts-service and reload.</Trans>
        </p>
      ) : null}
      {tts.status === 'ready' && !tts.data.ffmpeg ? (
        <p role="alert" className="text-sm text-error">
          <Trans>ffmpeg was not found. Install it to create audio.</Trans>
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm text-error">
          {error}
        </p>
      ) : null}

      {job ? (
        <div role="status" className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-sm">
          {running ? (
            <>
              <p className="font-medium">
                {planned > 0 ? <Trans>Narrating {chaptersDone} of {planned} chapters</Trans> : <Trans>Narrating</Trans>}
              </p>
              <progress
                value={planned > 0 ? chaptersDone : job.chunksDone}
                max={Math.max(planned > 0 ? planned : job.chunksTotal, 1)}
                aria-label={t`Narration progress`}
                className="h-1.5 w-32"
              />
              <p className="font-mono text-xs text-primary">{jobPercent}%</p>
              {runningChapter && job.chapterNumber && job.plan ? (
                <p className="min-w-0 max-w-full truncate" title={runningChapter.title}>
                  <Trans>
                    Chapter {job.chapterNumber} of {job.plan.length}: {runningChapter.title}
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
              {outdated.length > 0 ? (
                <Plural value={outdated.length} one="Narration finished, but # chapter is still outdated." other="Narration finished, but # chapters are still outdated." />
              ) : (
                <Trans>Narration finished.</Trans>
              )}
            </p>
          ) : null}
          {job.state === 'cancelled' ? (
            <p className="text-on-surface-variant">
              {job.voiceChanged ? (
                <Trans>Narration was paused, then the voice changed. Narrate all uses the new voice.</Trans>
              ) : remaining.length > 0 ? (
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
      ) : null}
    </section>
  );
}

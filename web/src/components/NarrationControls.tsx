import { useEffect, useRef, useState } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { BookDetail } from '../api/books';
import { narrationApi, remainingChapters, type NarrationInfo } from '../api/narration';
import { useAsync } from '../hooks/useAsync';

interface Props {
  book: BookDetail;
  narration: NarrationInfo | null;
  onChanged: () => void;
  /** Tells the page when the picked voice or speed differs from the saved one. */
  onDirtyChange?: (dirty: boolean) => void;
}

/** Voice picker, preview and the Narrate / Pause / Resume controls with progress. */
export function NarrationPanel({ book, narration, onChanged, onDirtyChange }: Props) {
  const { t } = useLingui();
  const tts = useAsync(() => narrationApi.ttsStatus(book.language), `tts:${book.language}`);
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
  useEffect(() => onDirtyChange?.(dirty), [dirty, onDirtyChange]);
  const included = new Set(book.chapters.filter((c) => !c.excluded).map((c) => c.id));
  const remaining = remainingChapters(job).filter((id) => included.has(id));
  const states = new Map((narration?.chapters ?? []).map((c) => [c.id, c.state]));
  const pending = book.chapters.filter((c) => !c.excluded && states.get(c.id) !== 'ready').length;
  const runningChapter = book.chapters.find((c) => c.id === job?.chapterId);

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

  const saveVoice = () =>
    guard(async () => {
      await narrationApi.setVoice(book.id, voice, speed);
      onChanged();
    });

  const voices = tts.status === 'ready' ? tts.data.voices : [];
  const percent = job && job.chunksTotal > 0 ? Math.round((job.chunksDone / job.chunksTotal) * 100) : 0;

  return (
    <section className="grid gap-4 rounded-2xl bg-surface-low p-4" aria-label={t`Narration`}>
      <h3 className="font-semibold">
        <Trans>Narration</Trans>
      </h3>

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

      <div className="grid gap-3 sm:grid-cols-2">
        <label className="text-sm">
          <Trans>Narrator voice</Trans>
          <select
            aria-label={t`Narrator voice`}
            value={voice}
            onChange={(e) => setVoice(e.target.value)}
            disabled={running}
            className="mt-1 min-h-11 w-full rounded-xl bg-surface-high px-3"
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
        <label className="text-sm">
          <Trans>Speed {speed.toFixed(2)}×</Trans>
          <input
            type="range"
            aria-label={t`Speed`}
            min={0.5}
            max={1.5}
            step={0.05}
            value={speed}
            onChange={(e) => setSpeed(Number(e.target.value))}
            disabled={running}
            className="mt-3 w-full"
          />
        </label>
      </div>

      <div className="flex flex-wrap gap-2">
        <button
          type="button"
          disabled={busy || !voice || !ready}
          onClick={preview}
          className="min-h-11 rounded-full bg-surface-high px-4 text-sm disabled:opacity-50"
        >
          <Trans>Preview voice</Trans>
        </button>
        <button
          type="button"
          disabled={busy || !dirty || running}
          onClick={saveVoice}
          className="min-h-11 rounded-full bg-surface-high px-4 text-sm disabled:opacity-50"
        >
          <Trans>Save voice</Trans>
        </button>
        {running ? (
          <button type="button" disabled={busy} onClick={pause} className="min-h-11 rounded-full bg-surface-high px-5 text-sm font-semibold">
            <Trans>Pause</Trans>
          </button>
        ) : (
          <>
            {remaining.length > 0 && !dirty ? (
              <button
                type="button"
                disabled={busy || !voice || !ready}
                onClick={resume}
                className="min-h-11 rounded-full bg-accent px-5 text-sm font-semibold text-on-primary disabled:opacity-50"
              >
                <Trans>Resume</Trans>
              </button>
            ) : null}
            <button
              type="button"
              disabled={busy || !voice || !ready || (pending === 0 && !dirty)}
              onClick={narrate}
              className={`min-h-11 rounded-full px-5 text-sm font-semibold disabled:opacity-50 ${remaining.length > 0 && !dirty ? 'bg-surface-high' : 'bg-accent text-on-primary'}`}
            >
              <Trans>Narrate all chapters</Trans>
            </button>
          </>
        )}
      </div>

      <p className="text-xs text-outline">
        <Trans>Narrate all skips chapters that are already narrated. Use Narrate again on a chapter to replace its audio.</Trans>
      </p>
      {job ? (
        <div role="status" className="grid gap-1 text-sm">
          {running ? (
            <>
              <progress value={job.chunksDone} max={Math.max(job.chunksTotal, 1)} aria-label={t`Narration progress`} className="w-full" />
              {runningChapter && job.chapterNumber && job.plan ? (
                <p>
                  <Trans>
                    Chapter {job.chapterNumber} of {job.plan.length}: {runningChapter.title}
                  </Trans>
                </p>
              ) : null}
              <p className="text-on-surface-variant">
                <Trans>
                  Narrating… {percent}% ({job.chunksDone} of {job.chunksTotal} passages)
                </Trans>
              </p>
            </>
          ) : null}
          {job.state === 'done' ? (
            <p className="text-on-surface-variant">
              <Trans>Narration finished.</Trans>
            </p>
          ) : null}
          {job.state === 'cancelled' ? (
            <p className="text-on-surface-variant">
              {remaining.length > 0 ? (
                <Trans>Narration paused. Finished passages are kept; Resume continues with the remaining chapters.</Trans>
              ) : (
                <Trans>Narration stopped. Finished passages are kept and will be reused.</Trans>
              )}
            </p>
          ) : null}
          {job.state === 'failed' ? (
            <p className="text-error">
              <Trans>Some chapters failed. See the list below.</Trans>
            </p>
          ) : null}
        </div>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm text-error">
          {error}
        </p>
      ) : null}
    </section>
  );
}

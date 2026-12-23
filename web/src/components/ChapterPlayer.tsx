import { useCallback, useMemo } from 'react';
import { Pause, Play } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { ChapterRef } from '../api/library';
import { narrationApi, type ChapterNarration, type ChapterPreview } from '../api/narration';
import { PlaybackError } from './PlaybackError';
import { useChapterAudio } from '../hooks/useChapterPreview';
import { usePlayer } from '../hooks/usePlayer';
import { formatClock } from '../lib/playback';

const SPEEDS = [0.75, 1, 1.25, 1.5, 1.75, 2, 2.5];

interface Props {
  bookId: string;
  chapterId: string;
  /** The Chapter's narration status; it must have audio. */
  status: ChapterNarration;
}

/**
 * The player docked under a Chapter's text. It never starts by itself. The player inside is made anew for every
 * audio version and shown only while it holds the audio the status names, so replaced audio is never played.
 */
export function ChapterPlayer({ bookId, chapterId, status }: Props) {
  const { t } = useLingui();
  const reported = status.audioVersion ?? '';
  const info = useChapterAudio(bookId, chapterId, '', reported);
  const audio = info.status === 'ready' && (info.data.audioVersion ?? '') === reported && info.data.parts.length > 0 ? info.data : null;
  return (
    <div role="group" aria-label={t`Chapter audio`} className="flex min-h-12 shrink-0 items-center py-1 gap-3 border-t border-surface-high bg-surface-low px-4 text-xs text-on-surface-variant">
      {audio ? (
        <Transport key={reported} bookId={bookId} chapterId={chapterId} audio={audio} />
      ) : info.status === 'error' ? (
        <p role="alert" className="min-w-0 flex-1 truncate text-error">
          {info.message}
        </p>
      ) : (
        <p role="status" className="flex-1">
          <Trans>Loading audio…</Trans>
        </p>
      )}
      {status.state === 'stale' ? (
        <span title={t`The text or voice changed after this audio was made.`} className="rounded bg-surface-highest px-1.5 py-0.5 text-primary">
          <Trans>Outdated</Trans>
        </span>
      ) : status.state === 'failed' || status.state === 'running' ? (
        // The status is about the new narration; whether the old audio still matches the text is not known here.
        <span title={t`This audio is from an earlier narration.`} className="rounded bg-surface-highest px-1.5 py-0.5">
          <Trans>Earlier audio</Trans>
        </span>
      ) : null}
    </div>
  );
}

function Transport({ bookId, chapterId, audio }: { bookId: string; chapterId: string; audio: ChapterPreview }) {
  const { t } = useLingui();
  const chapter = useMemo<ChapterRef>(
    () => ({
      id: chapterId,
      title: '',
      durationSeconds: audio.durationSeconds,
      parts: audio.parts.map((p) => ({ index: p.index, audio: '', timing: '', durationSeconds: p.durationSeconds, size: 0, firstSentence: '', lastSentence: '' })),
    }),
    [audio, chapterId]
  );
  const audioUrl = useCallback((part: number) => narrationApi.audioUrl(bookId, chapterId, part, audio.audioVersion), [bookId, chapterId, audio.audioVersion]);
  const player = usePlayer({ bookId, chapter, autoplay: false, onChapterEnd: () => {}, audioUrl });
  const length = Math.round(player.duration);
  const speeds = SPEEDS.includes(player.speed) ? SPEEDS : [...SPEEDS, player.speed].sort((a, b) => a - b);
  return (
    <>
      <button
        type="button"
        aria-label={player.playing ? t`Pause audio` : t`Play audio`}
        title={player.playing ? t`Pause audio` : t`Play audio`}
        disabled={player.loading && !player.playing}
        onClick={() => (player.playing ? player.pause() : player.play())}
        className="flex size-8 shrink-0 items-center justify-center rounded-full bg-surface-highest text-on-surface hover:bg-outline-variant focus-visible:outline focus-visible:outline-primary disabled:opacity-50"
      >
        {player.playing ? <Pause aria-hidden="true" className="size-4" /> : <Play aria-hidden="true" className="size-4" />}
      </button>
      <span className="font-mono">{formatClock(player.time)}</span>
      <input
        type="range"
        aria-label={t`Position`}
        aria-valuetext={t`${formatClock(player.time)} of ${formatClock(player.duration)}`}
        min={0}
        max={Math.max(1, length)}
        step={1}
        value={Math.min(Math.round(player.time), length)}
        onChange={(e) => player.seek(Number(e.target.value))}
        className="min-w-0 flex-1 accent-accent"
      />
      <span className="font-mono">{formatClock(player.duration)}</span>
      <select aria-label={t`Playback speed`} title={t`Playback speed`} value={player.speed} onChange={(e) => player.setSpeed(Number(e.target.value))} className="h-8 rounded-md bg-surface-high px-1.5">
        {speeds.map((s) => (
          <option key={s} value={s}>
            {s}×
          </option>
        ))}
      </select>
      {player.error ? (
        <PlaybackError failure={player.failure} className="min-w-0 max-w-64 leading-tight" />
      ) : null}
    </>
  );
}

import { Trans } from '@lingui/react/macro';
import { formatDuration, narrationApi, type ChapterNarration } from '../api/narration';

interface Props {
  bookId: string;
  chapterId: string;
  status?: ChapterNarration;
}

/** One audio player per narrated Part, so the author can check the result in Studio. */
export function ChapterAudio({ bookId, chapterId, status }: Props) {
  if (!status || status.parts === 0 || status.state === 'none') return null;
  const parts = Array.from({ length: status.parts }, (_, i) => i + 1);
  return (
    <section className="grid gap-2 rounded-2xl bg-surface-low p-4">
      <h3 className="font-semibold">
        <Trans>Audio</Trans> · {formatDuration(status.durationSeconds)}
      </h3>
      {status.state === 'stale' ? (
        <p className="text-sm text-primary">
          <Trans>The text or voice changed after this audio was made.</Trans>
        </p>
      ) : null}
      {parts.map((n) => (
        <div key={n} className="grid gap-1">
          <span className="text-xs text-outline">
            <Trans>Part {n}</Trans>
          </span>
          <audio controls preload="none" src={narrationApi.audioUrl(bookId, chapterId, n)} className="w-full" />
        </div>
      ))}
    </section>
  );
}

import { Trans, useLingui } from '@lingui/react/macro';
import { useEffect, useState } from 'react';
import { formatDuration, narrationApi, type ChapterNarration, type ChapterStorage } from '../api/narration';
import { useConfirm } from '../hooks/useConfirm';
import { formatBytes } from '../lib/formatBytes';
import { InlineConfirm } from './InlineConfirm';

interface Props {
  bookId: string;
  chapterId: string;
  status?: ChapterNarration;
  /** What the Chapter holds on disk, from the server; undefined until it loads. */
  storage?: ChapterStorage;
  /** A narration job of this Book is running: clearing is refused. */
  running?: boolean;
  /** Deletes the Chapter's audio and chunk cache; resolves with whether it worked. */
  onClear?: () => Promise<boolean>;
}

/**
 * One audio player per narrated Part, so the author can check the result in Studio, and Clear audio for the
 * Chapter. The section also shows when only unfinished chunk files are left (a paused job), so a Chapter can
 * start clean.
 */
export function ChapterAudio({ bookId, chapterId, status, storage, running = false, onClear }: Props) {
  const { t } = useLingui();
  const confirm = useConfirm();
  const [busy, setBusy] = useState(false);
  const [cleared, setCleared] = useState(false);
  const hasAudio = !!status && status.parts > 0 && status.state !== 'none';
  const leftover = !hasAudio && (storage?.cacheBytes ?? 0) > 0;
  useEffect(() => {
    // New audio after a clear brings the section back to normal.
    if (hasAudio || leftover) setCleared(false);
  }, [hasAudio, leftover]);
  const empty = cleared && !hasAudio && !leftover;
  const { fallback } = confirm;
  useEffect(() => {
    // The Clear button is gone once the audio is: focus moves to the section, which says what happened.
    if (empty) fallback.current?.focus();
  }, [empty, fallback]);
  if (!hasAudio && !leftover && !cleared) return null;
  const size = formatBytes((storage?.audioBytes ?? 0) + (storage?.cacheBytes ?? 0));
  const parts = hasAudio ? Array.from({ length: status.parts }, (_, i) => i + 1) : [];
  const off = running || busy || !onClear;
  const reasonId = `chapter-audio-reason-${chapterId}`;

  async function clear() {
    setBusy(true);
    const ok = (await onClear?.()) ?? false;
    setBusy(false);
    if (ok) setCleared(true);
    confirm.close();
  }

  return (
    <section ref={fallback} tabIndex={-1} aria-label={t`Audio`} className="grid gap-2 rounded-2xl bg-surface-low p-4 outline-none">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <h3 className="font-semibold">
          <Trans>Audio</Trans>
          {hasAudio ? <> · {formatDuration(status.durationSeconds)}</> : null}
        </h3>
        {hasAudio || leftover ? (
          <button
            type="button"
            ref={confirm.trigger}
            aria-disabled={off}
            aria-describedby={running ? reasonId : undefined}
            onClick={() => !off && confirm.ask()}
            className="ml-auto min-h-8 rounded-md bg-surface-high px-3 text-sm hover:bg-surface-highest aria-disabled:cursor-not-allowed aria-disabled:opacity-50 aria-disabled:hover:bg-surface-high"
          >
            <Trans>Clear audio</Trans>
          </button>
        ) : null}
      </div>
      {running ? (
        <p id={reasonId} className="text-xs text-on-surface-variant">
          <Trans>Narration is running</Trans>
        </p>
      ) : null}
      {empty ? (
        <p role="status" className="text-sm text-on-surface-variant">
          <Trans>Audio cleared. This chapter is not narrated.</Trans>
        </p>
      ) : null}
      {leftover ? (
        <p className="text-sm text-on-surface-variant">
          <Trans>An unfinished narration left about {formatBytes(storage?.cacheBytes ?? 0)} of passage files.</Trans>
        </p>
      ) : null}
      {confirm.asking ? (
        <InlineConfirm
          busy={busy}
          message={<Trans>Delete this chapter&apos;s audio and its chunk cache (about {size})? This cannot be undone and narrating again takes time. Passages shared with other chapters are made again when needed.</Trans>}
          confirmLabel={<Trans>Clear audio</Trans>}
          onCancel={confirm.close}
          onConfirm={() => void clear()}
        />
      ) : null}
      {status?.state === 'stale' && hasAudio ? (
        <p className="text-sm text-primary">
          <Trans>The text or voice changed after this audio was made.</Trans>
        </p>
      ) : null}
      {parts.map((n) => (
        <div key={n} className="grid gap-1">
          <span className="text-xs text-outline">
            <Trans>Part {n}</Trans>
          </span>
          <audio controls preload="none" src={narrationApi.audioUrl(bookId, chapterId, n, status?.audioVersion)} className="w-full" />
        </div>
      ))}
    </section>
  );
}

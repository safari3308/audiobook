import { Plural, Trans, useLingui } from '@lingui/react/macro';
import type { NarrationStorage as Storage } from '../api/narration';
import { useConfirm } from '../hooks/useConfirm';
import { formatBytes } from '../lib/formatBytes';
import { InlineConfirm } from './InlineConfirm';

interface Props {
  bookId: string;
  /** Sizes from the server; null while they load or when they could not be loaded. */
  storage: Storage | null;
  /** A job of this Book is running. */
  running: boolean;
  /** A job of this Book is paused with Chapters left to resume. */
  paused: boolean;
  busy: boolean;
  /** Deletes all audio and the chunk cache; resolves when done. */
  onClearAudio: () => Promise<void>;
  onClearCache: () => Promise<void>;
}

const secondary = 'min-h-8 rounded-md border border-surface-high bg-surface-high px-3 text-sm hover:bg-surface-highest aria-disabled:cursor-not-allowed aria-disabled:opacity-50 aria-disabled:hover:bg-surface-high';

/** The Narration tab's storage row: the chunk cache size, Clear chunk cache and Clear audio, each with an inline confirm. */
export function NarrationStorage({ bookId, storage, running, paused, busy, onClearAudio, onClearCache }: Props) {
  const { t } = useLingui();
  const audio = useConfirm();
  const cache = useConfirm();
  const reasonId = `storage-reason-${bookId}`;
  const hasAudio = (storage?.audioChapters ?? 0) > 0 || (storage?.cacheBytes ?? 0) > 0;
  const hasCache = (storage?.cacheBytes ?? 0) > 0;
  const audioReason = running ? t`Pause narration to clear` : paused ? t`Narration is paused. Resume or narrate all first.` : !storage ? '' : !hasAudio ? t`Nothing to clear` : '';
  const cacheReason = running ? t`Pause narration to clear` : storage && !hasCache ? t`Nothing to clear` : '';
  const audioOff = !storage || Boolean(audioReason) || busy;
  const cacheOff = !storage || Boolean(cacheReason) || busy;
  const size = formatBytes(storage?.cacheBytes ?? 0);
  const reason = audioReason || cacheReason;

  async function confirm(done: () => void, action: () => Promise<void>) {
    try {
      await action();
    } catch {
      // The page reports the failure; the confirm still closes.
    } finally {
      done();
    }
  }

  return (
    <section aria-label={t`Storage`} className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <p className="text-sm text-on-surface-variant">{storage ? <Trans>Chunk cache: {size}</Trans> : <Trans>Chunk cache: unknown</Trans>}</p>
        <button
          type="button"
          ref={cache.trigger}
          aria-disabled={cacheOff}
          aria-describedby={cacheReason ? reasonId : undefined}
          onClick={() => !cacheOff && cache.ask()}
          title={t`Deletes the saved passages. Narrated audio stays.`}
          className={secondary}
        >
          <Trans>Clear chunk cache</Trans>
        </button>
        <button type="button" ref={audio.trigger} aria-disabled={audioOff} aria-describedby={audioReason ? reasonId : undefined} onClick={() => !audioOff && audio.ask()} className={secondary}>
          <Trans>Clear audio</Trans>
        </button>
        {reason ? (
          <p id={reasonId} className="text-xs text-on-surface-variant">
            {reason}
          </p>
        ) : null}
      </div>
      {cache.asking ? (
        <InlineConfirm
          busy={busy}
          message={<Trans>Delete the chunk cache (about {size})? Narrated audio stays. Narrating again takes longer.</Trans>}
          confirmLabel={<Trans>Clear chunk cache</Trans>}
          onCancel={cache.close}
          onConfirm={() => void confirm(cache.close, onClearCache)}
        />
      ) : null}
      {audio.asking && storage ? (
        <InlineConfirm
          busy={busy}
          message={
            <Plural
              value={storage.audioChapters}
              one={`Delete audio for # chapter and the chunk cache (about ${size})? This cannot be undone and narrating again takes time.`}
              other={`Delete audio for # chapters and the chunk cache (about ${size})? This cannot be undone and narrating again takes time.`}
            />
          }
          confirmLabel={<Trans>Clear audio</Trans>}
          onCancel={audio.close}
          onConfirm={() => void confirm(audio.close, onClearAudio)}
        />
      ) : null}
    </section>
  );
}

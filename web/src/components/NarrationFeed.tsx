import { Trans, useLingui } from '@lingui/react/macro';
import type { NarrationEvent } from '../api/narration';

const MAX_HISTORY = 30;

/** What the feed panel shows, derived from the stored events. */
export interface FeedView {
  /** The chunk being narrated now, while the job runs. */
  now?: NarrationEvent;
  /** Finished or failed chunks, newest first. */
  history: NarrationEvent[];
  running: boolean;
}

export function summarize(events: NarrationEvent[]): FeedView {
  const last = events.at(-1);
  const running = last?.job?.state === 'running';
  let now: NarrationEvent | undefined;
  if (running) {
    for (let i = events.length - 1; i >= 0; i--) {
      if (events[i].kind === 'chunk-started') {
        now = events[i];
        break;
      }
      if (events[i].kind === 'chunk-done') break; // between two chunks
    }
  }
  const history = events.filter((e) => e.kind === 'chunk-done' || e.kind === 'chapter-failed').reverse().slice(0, MAX_HISTORY);
  return { now, history, running };
}

interface Props {
  events: NarrationEvent[];
  onClear: () => void;
}

/** The Narration Feed: what is being narrated, what waits, and what just finished. Presentational. */
export function NarrationFeed({ events, onClear }: Props) {
  const { t } = useLingui();
  const view = summarize(events);
  return (
    <section aria-label={t`Narration feed`} className="grid gap-3">
      <div className="flex items-center justify-between">
        <h3 className="text-sm font-semibold">
          <Trans>Narration feed</Trans>
        </h3>
        <button type="button" disabled={events.length === 0} onClick={onClear} className="min-h-8 rounded-lg px-3 text-xs text-on-surface-variant disabled:opacity-40">
          <Trans>Clear</Trans>
        </button>
      </div>
      {events.length === 0 ? (
        <p className="text-sm text-outline">
          <Trans>Nothing narrated yet.</Trans>
        </p>
      ) : (
        <>
          {view.now ? (
            <div className="rounded-lg bg-surface-high p-3 ring-1 ring-primary" aria-current="true">
              <p className="text-xs text-primary">
                <Trans>Narrating now</Trans> · {view.now.chapterTitle} · {view.now.chunk}/{view.now.chunks}
              </p>
              <p className="mt-1 text-sm">{view.now.text}</p>
            </div>
          ) : null}
          {view.now?.upcoming?.length ? (
            <ol aria-label={t`Up next`} className="grid gap-1">
              {view.now.upcoming.map((text, i) => (
                <li key={i} className="truncate rounded-lg bg-surface-low px-3 py-2 text-sm text-on-surface-variant">
                  {text}
                </li>
              ))}
            </ol>
          ) : null}
          <ul aria-label={t`Recent`} className="grid gap-1">
            {view.history.map((e) => (
              <li key={e.seq} className={`rounded-lg px-3 py-2 text-sm ${e.kind === 'chapter-failed' ? 'bg-surface-low text-error' : 'bg-surface-low text-on-surface-variant'}`}>
                <span className="block truncate">{e.kind === 'chapter-failed' ? e.error : e.text}</span>
                <span className="text-xs text-outline">
                  {e.chapterTitle}
                  {e.chunk ? ` · ${e.chunk}/${e.chunks}` : ''}
                  {e.cached ? <> · <Trans>from cache</Trans></> : null}
                </span>
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  );
}

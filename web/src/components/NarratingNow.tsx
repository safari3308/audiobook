import { Trans, useLingui } from '@lingui/react/macro';
import type { ConsoleEntry } from '../api/console';

/** Passages shown under "Narrating now"; the panel is short, so one is enough. */
const UP_NEXT = 1;

/** The passage being narrated, or undefined between two passages. `events` are one Book's, oldest first;
 * entries of other sources in between do not count. */
export function narratingNow(events: ConsoleEntry[]): ConsoleEntry | undefined {
  for (let i = events.length - 1; i >= 0; i--) {
    const e = events[i];
    if (e.source !== 'narration') continue;
    return e.kind === 'chunk-started' ? e : undefined;
  }
  return undefined;
}

/** What is being narrated and what waits. Presentational. */
export function NarratingNow({ events }: { events: ConsoleEntry[] }) {
  const { t } = useLingui();
  const now = narratingNow(events);
  if (!now) return null;
  return (
    <div className="grid shrink-0 grid-cols-[minmax(0,1fr)] rounded-lg bg-surface-high px-3 py-1 ring-1 ring-inset ring-primary" aria-current="true">
      <p className="truncate text-xs text-primary">
        <Trans>Narrating now</Trans> · {now.chapterTitle} · {now.chunk}/{now.chunks}
      </p>
      {/* The list below has the whole passage; here one line leaves the list its room. */}
      <p className="line-clamp-1 break-words text-sm">{now.text}</p>
      {now.upcoming?.length ? (
        <ol aria-label={t`Up next`} className="grid grid-cols-[minmax(0,1fr)] text-xs text-on-surface-variant">
          {now.upcoming.slice(0, UP_NEXT).map((text, i) => (
            <li key={i}>
              <span className="line-clamp-1 break-words">{text}</span>
            </li>
          ))}
        </ol>
      ) : null}
    </div>
  );
}

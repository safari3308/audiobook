import { useRef } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import { Plural, Trans, useLingui } from '@lingui/react/macro';
import { useChoiceNames } from '../hooks/useChoiceNames';
import type { ResultRow } from '../lib/chapterCheck';

interface Props {
  rows: ResultRow[];
  /** Jumps and repeats the whole Book would still have. */
  problems: number;
  /** New Chapters that are not narrated because the Chapter they come from is not. */
  skipped: number;
}

const LINE = 32;

function Problem({ problem }: { problem: NonNullable<ResultRow['problem']> }) {
  if ('repeat' in problem) return <Trans>Repeats {problem.repeat}</Trans>;
  const { from, to } = problem;
  return from === to ? <Trans>Missing {from}</Trans> : <Trans>Missing {from}–{to}</Trans>;
}

/** The Chapters around each change and each wrong number, before and after the split. Only the lines in view are drawn. */
export function ResultList({ rows, problems, skipped }: Props) {
  const { t } = useLingui();
  const choiceNames = useChoiceNames();
  const scroller = useRef<HTMLDivElement>(null);
  const virtual = useVirtualizer({ count: rows.length, getScrollElement: () => scroller.current, estimateSize: () => LINE, getItemKey: (i) => rows[i].key, overscan: 8 });
  const columns = 'grid grid-cols-2 gap-3 px-4';
  return (
    <>
      <p role="status" className="shrink-0 px-4 pb-2 text-sm text-on-surface-variant">
        {problems === 0 ? <Trans>No missing or repeated chapter numbers.</Trans> : <Plural value={problems} one="# place still has missing or repeated numbers." other="# places still have missing or repeated numbers." />}
      </p>
      {skipped > 0 ? (
        <p role="status" className="mx-4 mb-2 shrink-0 rounded-lg bg-primary/10 px-3 py-2 text-sm text-primary">
          <Plural value={skipped} one="# new chapter will not be narrated, because the chapter it comes from is not set to Narrate." other="# new chapters will not be narrated, because the chapters they come from are not set to Narrate." />
        </p>
      ) : null}
      {rows.every((r) => r.kind === 'same' || r.kind === 'skip') ? (
        <p className="shrink-0 px-4 pb-2 text-sm text-on-surface-variant">
          <Trans>Nothing is selected, so the chapters stay as they are.</Trans>
        </p>
      ) : null}
      {rows.length > 0 ? (
        <div aria-hidden="true" className={`${columns} shrink-0 border-b border-surface-high pb-1 text-xs text-outline`}>
          <span>
            <Trans>Before</Trans>
          </span>
          <span>
            <Trans>After</Trans>
          </span>
        </div>
      ) : null}
      {/* Focusable, so the keyboard can scroll it. */}
      <div ref={scroller} tabIndex={rows.length > 0 ? 0 : -1} role="group" aria-label={t`Chapters before and after`} className="min-h-0 flex-1 overflow-y-auto focus-visible:outline focus-visible:-outline-offset-1 focus-visible:outline-primary">
        <div role="list" className="relative w-full" style={{ height: virtual.getTotalSize() }}>
          {virtual.getVirtualItems().map((v) => {
            const r = rows[v.index];
            return (
              <div key={v.key} role="listitem" className={`${columns} absolute inset-x-0 top-0 h-8 items-center text-sm ${r.kind === 'new' ? 'bg-primary/10' : ''}`} style={{ transform: `translateY(${v.start}px)` }}>
                {r.kind === 'skip' ? (
                  <span className="col-span-2 text-outline">…</span>
                ) : (
                  <>
                    <span className="truncate text-on-surface-variant" title={r.before || undefined}>
                      {r.before}
                    </span>
                    <span className="flex min-w-0 items-center gap-2">
                      <span className={`min-w-0 flex-1 truncate ${r.choice !== 'narrate' ? 'text-outline' : r.kind === 'new' ? 'font-medium text-primary' : ''}`} title={r.after}>
                        {r.after}
                      </span>
                      {r.choice !== 'narrate' ? (
                        <span className="shrink-0 text-xs text-outline">
                          {choiceNames[r.choice]}
                        </span>
                      ) : null}
                      {r.problem ? (
                        <span className="shrink-0 text-xs text-error">
                          <Problem problem={r.problem} />
                        </span>
                      ) : null}
                    </span>
                  </>
                )}
              </div>
            );
          })}
        </div>
      </div>
    </>
  );
}

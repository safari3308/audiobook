import { Trans, useLingui } from '@lingui/react/macro';
import type { Problem } from '../lib/problems';

/** Rendering thousands of rows would slow the panel; the count badge still counts them all. */
export const MAX_PROBLEM_ROWS = 200;

interface Props {
  problems: Problem[];
  /** Opens the Problem's Chapter (as a preview tab). */
  onOpen: (chapterId: string) => void;
}

function Describe({ problem }: { problem: Problem }) {
  switch (problem.kind) {
    case 'failed':
      return <Trans>Narration failed{problem.error ? `: ${problem.error}` : ''}</Trans>;
    case 'stale':
      return <Trans>Audio is outdated, narrate again</Trans>;
    default:
      return problem.missing ? (
        <Trans>
          Chapters {problem.missing.from} to {problem.missing.to} are missing before this one
        </Trans>
      ) : (
        <Trans>Chapter number {problem.repeat} repeats or goes back</Trans>
      );
  }
}

/** The Problems tab: Chapters that need attention. Presentational. */
export function ProblemsList({ problems, onOpen }: Props) {
  const { t } = useLingui();
  if (problems.length === 0) {
    return (
      <p role="status" className="text-sm text-outline">
        <Trans>No problems found.</Trans>
      </p>
    );
  }
  const shown = problems.slice(0, MAX_PROBLEM_ROWS);
  return (
    <div className="grid gap-2">
      <ul aria-label={t`Problems`} className="grid gap-px">
        {shown.map((p) => (
          <li key={p.id}>
            <button
              type="button"
              onClick={() => onOpen(p.chapterId)}
              className="flex w-full items-start gap-3 rounded px-2 py-1.5 text-left text-sm hover:bg-surface-high focus-visible:outline focus-visible:outline-primary"
            >
              <span aria-hidden="true" className={`mt-1.5 size-2 shrink-0 rounded-full ${p.kind === 'failed' ? 'bg-error' : 'bg-accent'}`} />
              <span className="grid min-w-0 flex-1">
                <span className="truncate">{p.chapterTitle}</span>
                <span className={`truncate text-xs ${p.kind === 'failed' ? 'text-error' : 'text-on-surface-variant'}`}>
                  <Describe problem={p} />
                </span>
              </span>
            </button>
          </li>
        ))}
      </ul>
      {problems.length > shown.length ? (
        <p className="px-2 text-xs text-outline">
          <Trans>Showing the first {shown.length} of {problems.length} problems.</Trans>
        </p>
      ) : null}
    </div>
  );
}

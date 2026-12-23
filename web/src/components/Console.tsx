import { Trans, useLingui } from '@lingui/react/macro';
import { useLingui as useI18n } from '@lingui/react';
import { sources, type ConsoleEntry, type Source } from '../api/console';
import { sourceNames } from '../lib/consoleMessage';
import type { ConsoleFilters } from '../lib/consoleView';
import { ConsoleList, type ChapterTarget } from './ConsoleList';

interface Props {
  /** The entries that pass the filters. */
  entries: ConsoleEntry[];
  /** Whether there is anything at all, filtered out or not. */
  empty: boolean;
  filters: ConsoleFilters;
  onFilters: (filters: ConsoleFilters) => void;
  onCopy: () => void;
  copied: '' | 'done' | 'failed';
  onClear: () => void;
  visible: boolean;
  /** The run of Studio: a new one starts its numbers over, so the list starts over too. */
  run: string;
  chapterTarget: (e: ConsoleEntry) => ChapterTarget;
}

/** The toolbar and the list of everything Studio did. Presentational. */
export function Console({ entries, empty, filters, onFilters, onCopy, copied, onClear, visible, run, chapterTarget }: Props) {
  const { t } = useLingui();
  const { i18n } = useI18n();
  const button = 'min-h-8 rounded-lg px-3 text-xs text-on-surface-variant hover:bg-surface-high focus-visible:outline focus-visible:outline-primary aria-disabled:opacity-40';
  const toggle = `${button} aria-pressed:bg-surface-highest aria-pressed:text-primary`;
  return (
    <section aria-label={t`Console`} className="flex min-h-0 flex-1 flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2 text-xs">
        <select
          aria-label={t`Source`}
          value={filters.source}
          onChange={(e) => onFilters({ ...filters, source: e.target.value as Source | '' })}
          className="min-h-8 rounded-lg bg-surface-high px-2 text-on-surface focus-visible:outline focus-visible:outline-primary"
        >
          <option value="">{t`All sources`}</option>
          {sources.map((s) => (
            <option key={s} value={s}>
              {i18n._(sourceNames[s])}
            </option>
          ))}
        </select>
        <label className="flex min-h-8 items-center gap-1.5 text-on-surface-variant">
          <input type="checkbox" checked={filters.problemsOnly} onChange={(e) => onFilters({ ...filters, problemsOnly: e.target.checked })} className="size-4 accent-primary" />
          <Trans>Warnings and errors only</Trans>
        </label>
        <div role="group" aria-label={t`Books shown`} className="flex gap-1">
          <button type="button" aria-pressed={!filters.allBooks} onClick={() => onFilters({ ...filters, allBooks: false })} className={toggle}>
            <Trans>This Book</Trans>
          </button>
          <button type="button" aria-pressed={filters.allBooks} onClick={() => onFilters({ ...filters, allBooks: true })} className={toggle}>
            <Trans>All Books</Trans>
          </button>
        </div>
        <span role="status" className="ml-auto text-on-surface-variant">
          {copied === 'done' ? <Trans>Copied.</Trans> : null}
          {copied === 'failed' ? <Trans>Could not copy.</Trans> : null}
        </span>
        <button type="button" aria-disabled={entries.length === 0} onClick={entries.length === 0 ? undefined : onCopy} className={button}>
          <Trans>Copy</Trans>
        </button>
        {/* Not `disabled`: clearing empties the list, and the button that did it must keep the focus. */}
        <button type="button" aria-disabled={empty} onClick={empty ? undefined : onClear} className={button}>
          <Trans>Clear</Trans>
        </button>
      </div>
      <ConsoleList key={run} entries={entries} visible={visible} chapterTarget={chapterTarget} />
    </section>
  );
}

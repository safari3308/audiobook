import { useCallback, useEffect, useMemo, useState } from 'react';
import { useLingui } from '@lingui/react';
import type { ConsoleEntry } from '../api/console';
import { consoleMessage } from '../lib/consoleMessage';
import { consoleText, filterEntries, inScope, loadFilters, loadSeen, markSeen, saveFilters, saveSeen, seenUpTo, type ConsoleFilters } from '../lib/consoleView';
import { browserStorage } from '../lib/layoutStorage';

/**
 * The Console of one Book's workspace: the filters (remembered in the browser), the shown entries, copying them,
 * the errors not yet seen and the newest one to announce. `visible` says whether the Console is on screen.
 */
export function useConsole(bookId: string, entries: ConsoleEntry[], run: string, visible: boolean) {
  const { i18n } = useLingui();
  const [filters, setFiltersState] = useState<ConsoleFilters>(() => loadFilters(browserStorage()));
  const setFilters = useCallback((next: ConsoleFilters) => {
    saveFilters(browserStorage(), next);
    setFiltersState(next);
  }, []);
  const shown = useMemo(() => filterEntries(entries, bookId, filters), [entries, bookId, filters]);
  const newest = entries.at(-1)?.seq ?? 0;

  const [seen, setSeen] = useState(() => loadSeen(browserStorage()));
  // Adjusted while rendering, so the count never flashes on an open Console.
  if (visible && run && newest > seenUpTo(seen, run, bookId)) setSeen(markSeen(seen, run, bookId, newest));
  useEffect(() => {
    if (seen.run) saveSeen(browserStorage(), seen);
  }, [seen]);
  const errorsInScope = entries.filter((e) => e.level === 'error' && inScope(e, bookId, filters.allBooks));
  const unread = visible ? 0 : errorsInScope.filter((e) => e.seq > seenUpTo(seen, run, bookId)).length;

  // Screen readers hear errors that happen from now on: the list a view starts with is not news.
  const [start, setStart] = useState<{ run: string; seq: number } | null>(null);
  if (run && start?.run !== run) setStart({ run, seq: start ? 0 : newest });
  const latest = errorsInScope.at(-1);
  const news = latest && start && start.run === run && latest.seq > start.seq ? latest : undefined;
  const announce = news ? [consoleMessage(i18n, news), news.chapterTitle].filter(Boolean).join(' · ') : '';

  const [copied, setCopied] = useState<'' | 'done' | 'failed'>('');
  useEffect(() => {
    if (!copied) return;
    const timer = window.setTimeout(() => setCopied(''), 3000);
    return () => window.clearTimeout(timer);
  }, [copied]);
  const copy = useCallback(() => {
    void Promise.resolve()
      .then(() => navigator.clipboard.writeText(consoleText(i18n, shown)))
      .then(
        () => setCopied('done'),
        () => setCopied('failed')
      );
  }, [i18n, shown]);

  // The number tells two errors with the same words apart, so the second one is heard too.
  return { filters, setFilters, shown, unread, announce, announced: news?.seq ?? 0, copy, copied };
}
